// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package reality

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func startTestCover(t *testing.T, domain string) string {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: domain},
		DNSNames:     []string{domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := tls.NewListener(ln, &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{"h2", "http/1.1"},
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
	})
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "COVER-OK")
		}),
	}
	go func() { _ = srv.Serve(tlsLn) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return ln.Addr().String()
}

func TestDeriveKeysFromPSK(t *testing.T) {
	if _, _, _, err := DeriveKeysFromPSK(nil); err == nil {
		t.Fatal("expected error for empty PSK")
	}
	p1, pub1, sid1, err := DeriveKeysFromPSK([]byte("psk-one-0123456789"))
	if err != nil {
		t.Fatal(err)
	}
	p2, pub2, sid2, err := DeriveKeysFromPSK([]byte("psk-one-0123456789"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p1.Bytes(), p2.Bytes()) || !bytes.Equal(pub1, pub2) || sid1 != sid2 {
		t.Fatal("DeriveKeysFromPSK is not deterministic")
	}
	_, pub3, sid3, err := DeriveKeysFromPSK([]byte("psk-two-9876543210"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(pub1, pub3) || sid1 == sid3 {
		t.Fatal("distinct PSKs produced identical REALITY keys")
	}
}

func TestRealityHandshakeAndFallbacks(t *testing.T) {
	const domain = "cover.reality.test"
	coverAddr := startTestCover(t, domain)

	priv, pub, shortID, err := DeriveKeysFromPSK([]byte("reality-unit-test-psk"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := BuildRealityConfig(ServerConfig{
		CoverAddr:   coverAddr,
		ServerNames: ServerNamesFor(coverAddr, domain, "www.microsoft.com"),
		PrivateKey:  priv,
		ShortIDs:    map[[8]byte]bool{shortID: true},
		MaxTimeDiff: 5 * time.Minute,
	})
	EnsurePostHandshakeDetected(cfg)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	acceptOne := func() (net.Conn, error) {
		raw, err := ln.Accept()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return ServerHandshake(ctx, raw, cfg)
	}

	t.Run("authenticated_roundtrip_and_unwrap", func(t *testing.T) {
		srvErr := make(chan error, 1)
		go func() {
			sc, err := acceptOne()
			if err != nil {
				srvErr <- err
				return
			}
			defer sc.Close()
			var buf [16]byte
			if _, err := io.ReadFull(sc, buf[:]); err != nil {
				srvErr <- err
				return
			}
			_, err = sc.Write(buf[:])
			srvErr <- err
		}()
		raw, err := net.DialTimeout("tcp", ln.Addr().String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cc, err := UClient(ctx, raw, ClientConfig{
			ServerName:  domain,
			PublicKey:   pub,
			ShortID:     shortID,
			Fingerprint: "firefox", // falls back cleanly to Chrome preset carrying X25519MLKEM768
		})
		if err != nil {
			t.Fatalf("UClient failed: %v", err)
		}
		defer cc.Close()
		if !cc.Verified() || cc.Fingerprint() != "chrome" {
			t.Fatalf("unexpected client state: verified=%v fp=%q", cc.Verified(), cc.Fingerprint())
		}
		// Ensure NetConn() unwraps down to *net.TCPConn.
		var cur net.Conn = cc
		foundTCP := false
		for i := 0; i < 6 && cur != nil; i++ {
			if _, ok := cur.(*net.TCPConn); ok {
				foundTCP = true
				break
			}
			if u, ok := cur.(interface{ NetConn() net.Conn }); ok {
				cur = u.NetConn()
			} else {
				break
			}
		}
		if !foundTCP {
			t.Fatal("failed to unwrap UConn to *net.TCPConn")
		}
		want := []byte("0123456789abcdef")
		if _, err := cc.Write(want); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len(want))
		if _, err := io.ReadFull(cc, got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("echo mismatch: got %q want %q", got, want)
		}
		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("wrong_psk_falls_back_to_cover", func(t *testing.T) {
		_, wrongPub, wrongSID, _ := DeriveKeysFromPSK([]byte("wrong-psk-9999"))
		srvErr := make(chan error, 1)
		go func() {
			sc, err := acceptOne()
			if err == nil && sc != nil {
				sc.Close()
			}
			srvErr <- err
		}()
		raw, err := net.DialTimeout("tcp", ln.Addr().String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cc, err := UClient(ctx, raw, ClientConfig{
			ServerName: domain,
			PublicKey:  wrongPub,
			ShortID:    wrongSID,
		})
		if err == nil {
			cc.Close()
			t.Fatal("expected wrong PSK client to fail REALITY verification")
		}
		if err := <-srvErr; err == nil || !strings.Contains(err.Error(), "REALITY") {
			t.Fatalf("expected server fallback error, got %v", err)
		}
	})

	t.Run("wrong_sni_falls_back_to_cover", func(t *testing.T) {
		srvErr := make(chan error, 1)
		go func() {
			sc, err := acceptOne()
			if err == nil && sc != nil {
				sc.Close()
			}
			srvErr <- err
		}()
		raw, err := net.DialTimeout("tcp", ln.Addr().String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cc, err := UClient(ctx, raw, ClientConfig{
			ServerName: "other.example.test",
			PublicKey:  pub,
			ShortID:    shortID,
		})
		if err == nil {
			cc.Close()
			t.Fatal("expected wrong SNI client to fail REALITY verification")
		}
		if err := <-srvErr; err == nil {
			t.Fatal("expected server to reject wrong SNI")
		}
	})

	t.Run("expired_timestamp_rejected", func(t *testing.T) {
		srvErr := make(chan error, 1)
		go func() {
			sc, err := acceptOne()
			if err == nil && sc != nil {
				sc.Close()
			}
			srvErr <- err
		}()
		raw, err := net.DialTimeout("tcp", ln.Addr().String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cc, err := UClient(ctx, raw, ClientConfig{
			ServerName: domain,
			PublicKey:  pub,
			ShortID:    shortID,
			Now:        func() time.Time { return time.Now().Add(-10 * time.Minute) },
		})
		if err == nil {
			cc.Close()
			t.Fatal("expected expired timestamp client to fail")
		}
		if err := <-srvErr; err == nil {
			t.Fatal("expected server to reject expired timestamp")
		}
	})
}
