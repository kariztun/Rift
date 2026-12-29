package rift

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"io"
	"math/bits"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	xtlsreality "github.com/kariztun/rift/internal/xtls/reality"
	"github.com/kariztun/rift/internal/xtls/xhttp"
)

func runSessionRoundTrip(t *testing.T, cliIO PacketIO, srvRaw RawIO, key []byte, size int) {
	t.Helper()
	srv := NewServer(Config{Key: key, Server: true}, srvRaw)
	t.Cleanup(func() { srv.Close() })

	cli, err := NewSession(Config{Key: key, SID: 0x51525354}, cliIO)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { cli.Close() })

	payload := make([]byte, size)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		var s *Session
		select {
		case s = <-srv.New:
		case <-time.After(10 * time.Second):
			errCh <- fmt.Errorf("timed out waiting for server session")
			return
		}
		st, err := s.Accept()
		if err != nil {
			errCh <- fmt.Errorf("accept: %w", err)
			return
		}
		buf := make([]byte, size)
		if _, err := io.ReadFull(st, buf); err != nil {
			errCh <- fmt.Errorf("server read: %w", err)
			return
		}
		if !bytes.Equal(buf, payload) {
			errCh <- fmt.Errorf("server payload mismatch")
			return
		}
		if err := writeFull(st, buf); err != nil {
			errCh <- fmt.Errorf("server write: %w", err)
			return
		}
		st.CloseWrite()
		errCh <- nil
	}()

	st, err := cli.OpenStream()
	if err != nil {
		t.Fatalf("OpenStream: %v", err)
	}
	if err := writeFull(st, payload); err != nil {
		t.Fatalf("client write: %v", err)
	}
	got := make([]byte, size)
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("client read: %v", err)
	}
	st.CloseWrite()
	if !bytes.Equal(got, payload) {
		t.Fatalf("client echo mismatch")
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server goroutine timed out")
	}
}

func TestStealthDirectAndReverse(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	t.Run("direct", func(t *testing.T) {
		ps, err := NewStealthPoolServer("127.0.0.1:0", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewStealthPoolClient(ps.Addr().String(), 2, key, StealthClientOptions{})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)
	})
	t.Run("reverse", func(t *testing.T) {
		ps, err := NewStealthPoolServer("127.0.0.1:0", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewStealthPoolClient(ps.Addr().String(), 2, key, StealthClientOptions{})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps), NewReverseDialRaw(pc), key, 128<<10)
	})
}

func TestStealthWireOpacityAndProbeSilence(t *testing.T) {
	key := []byte("stealth-probe-key-1234567890abcd")
	ps, err := NewStealthPoolServer("127.0.0.1:0", key, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()

	c, err := net.DialTimeout("tcp", ps.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = c.Write([]byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"))
	var buf [64]byte
	n, _ := c.Read(buf[:])
	if n != 0 {
		t.Fatalf("stealth responded with %d bytes to active probe", n)
	}
}

func TestStealthMultiFrameCoalesce(t *testing.T) {
	key := []byte("stealth-coalesce-key-1234567890a")
	keys, err := deriveStealthKeys(key)
	if err != nil {
		t.Fatal(err)
	}
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	errCh := make(chan error, 1)
	var sc *stealthConn
	go func() {
		var err error
		sc, err = stealthServerHandshake(c2, keys, false)
		errCh <- err
	}()
	cc, err := stealthClientHandshake(c1, keys, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	defer sc.Close()

	var want []byte
	go func() {
		for i := 0; i < 8; i++ {
			msg := []byte(fmt.Sprintf("frame-%02d-payload", i))
			_, _ = cc.Write(msg)
		}
	}()
	for i := 0; i < 8; i++ {
		want = append(want, []byte(fmt.Sprintf("frame-%02d-payload", i))...)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(sc, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("coalesced mismatch: got %q want %q", got, want)
	}
}

func TestSudokuDirectAndReverse(t *testing.T) {
	key := []byte("sudoku-test-key-0123456789abcdef")
	t.Run("direct", func(t *testing.T) {
		ps, err := NewSudokuPoolServer("127.0.0.1:0", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewSudokuPoolClient(ps.Addr().String(), 2, key, StealthClientOptions{})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)
	})
	t.Run("reverse", func(t *testing.T) {
		ps, err := NewSudokuPoolServer("127.0.0.1:0", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewSudokuPoolClient(ps.Addr().String(), 2, key, StealthClientOptions{})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps), NewReverseDialRaw(pc), key, 128<<10)
	})
}

func TestSudokuKeyDerivedAlphabet(t *testing.T) {
	t1 := newSudokuTable([]byte("psk-alpha-one-1234567890"))
	t2 := newSudokuTable([]byte("psk-beta-two-0987654321"))
	if t1.enc == t2.enc {
		t.Fatal("distinct PSKs produced identical sudoku alphabets")
	}
	// Verify every byte emitted on the wire is printable ASCII (0x20..0x7e or '\n').
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	var wire bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, err := b.Read(buf)
			if n > 0 {
				wire.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	sc := newSudokuConn(a, t1)
	raw := make([]byte, 8192)
	rand.Read(raw)
	if _, err := sc.Write(raw); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	<-done
	wb := wire.Bytes()
	if len(wb) <= len(raw) {
		t.Fatalf("expected expanded wire output, got %d <= %d", len(wb), len(raw))
	}
	hw := 0
	for _, x := range wb {
		if x != '\n' && (x < 0x20 || x > 0x7e) {
			t.Fatalf("non-printable byte 0x%02x emitted by sudoku", x)
		}
		hw += bits.OnesCount8(x)
	}
	avgHW := float64(hw) / float64(len(wb))
	t.Logf("sudoku wire ratio=%.3f avg_hamming=%.2f", float64(len(wb))/float64(len(raw)), avgHW)
}

func TestSudokuCodecEdgeCases(t *testing.T) {
	tbl := newSudokuTable([]byte("edge-case-key"))
	for _, sz := range []int{1, 2, 3, 4, 5, 17, 255, 1024, 4099} {
		c1, c2 := net.Pipe()
		sc1, sc2 := newSudokuConn(c1, tbl), newSudokuConn(c2, tbl)
		src := make([]byte, sz)
		rand.Read(src)
		go func() {
			_, _ = sc1.Write(src)
			_ = c1.Close()
		}()
		dst := make([]byte, sz)
		if _, err := io.ReadFull(sc2, dst); err != nil {
			_ = c2.Close()
			t.Fatalf("size %d read: %v", sz, err)
		}
		_ = c2.Close()
		if !bytes.Equal(src, dst) {
			t.Fatalf("size %d round-trip mismatch", sz)
		}
	}
}

func TestSudokuProbeSilence(t *testing.T) {
	key := []byte("sudoku-probe-key-1234567890abcd")
	ps, err := NewSudokuPoolServer("127.0.0.1:0", key, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	c, err := net.DialTimeout("tcp", ps.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = c.Write([]byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"))
	var buf [64]byte
	n, _ := c.Read(buf[:])
	if n != 0 {
		t.Fatalf("sudoku responded with %d bytes to active probe", n)
	}
}

func TestXHTTPDirectAndReverse(t *testing.T) {
	key := []byte("xhttp-test-key-0123456789abcdef0")
	t.Run("direct", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)
	})
	t.Run("reverse", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps), NewReverseDialRaw(pc), key, 128<<10)
	})
	t.Run("decoy_fallback", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		cli := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		resp, err := cli.Get("https://" + ps.Addr().String() + "/api/sync/0123456789abcdef0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "nginx") {
			t.Fatalf("expected nginx 404 decoy, got %d %q", resp.StatusCode, string(body))
		}
		if pad := resp.Header.Get("X-Padding"); pad != "" {
			t.Fatalf("decoy response leaked X-Padding header: %q", pad)
		}
	})
	t.Run("invalid_padding_gets_nginx_decoy", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		sid := "0123456789abcdef0123456789abcdef"
		req, err := http.NewRequest(http.MethodGet, "https://"+ps.Addr().String()+"/api/sync/"+sid, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Valid token, missing/invalid padding -> must behave identically to decoy with zero X-Padding leak.
		req.Header.Set(xhttpTokenHdr, xhttpToken(key, sid))
		cli := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		resp, err := cli.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "nginx") {
			t.Fatalf("expected nginx 404 on invalid padding, got %d %q", resp.StatusCode, string(body))
		}
		if pad := resp.Header.Get("X-Padding"); pad != "" {
			t.Fatalf("invalid-padding response leaked X-Padding header: %q", pad)
		}
	})
	t.Run("packet_up_large_multichunk", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true, XHTTPMode: "packet-up"})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true, XHTTPMode: "packet-up"})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 1536<<10)
	})
	t.Run("stream_up_direct_and_reverse", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true, XHTTPMode: "stream-up"})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)

		ps2, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc2, err := NewXHTTPPoolClient(ps2.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true, XHTTPMode: "stream-up"})
		if err != nil {
			_ = ps2.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps2), NewReverseDialRaw(pc2), key, 128<<10)
	})
	t.Run("stream_one_direct_and_reverse", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true, XHTTPMode: "stream-one"})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)

		ps2, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc2, err := NewXHTTPPoolClient(ps2.Addr().String(), 2, key, HTTPClientOptions{Path: "/api/sync", Secure: true, XHTTPMode: "stream-one"})
		if err != nil {
			_ = ps2.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps2), NewReverseDialRaw(pc2), key, 128<<10)
	})
	t.Run("xmux_rotation_under_load", func(t *testing.T) {
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{
			Path:      "/api/sync",
			Secure:    true,
			XHTTPMode: "packet-up",
			XHTTPXmux: &xhttp.XmuxConfig{
				MaxConnections:   xhttp.RangeConfig{From: 1, To: 1},
				MaxConcurrency:   xhttp.RangeConfig{From: 8, To: 8},
				HMaxRequestTimes: xhttp.RangeConfig{From: 2, To: 2},
				HMaxReusableSecs: xhttp.RangeConfig{From: 60, To: 60},
			},
		})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 1536<<10)
	})
	t.Run("custom_path_probeguard", func(t *testing.T) {
		const cpath = "/api/1c0849689227"
		pgKey := ProbeGuardKey(key)
		t.Run("direct_tcpaddr", func(t *testing.T) {
			ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: cpath, Secure: true, ProbeGuard: pgKey})
			if err != nil {
				t.Fatal(err)
			}
			pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: cpath, Secure: true, ProbeGuard: pgKey})
			if err != nil {
				_ = ps.Close()
				t.Fatal(err)
			}
			srv := NewServer(Config{Key: key, Server: true}, ps)
			t.Cleanup(func() { srv.Close() })
			cli, err := NewSession(Config{Key: key, SID: 0x51525355}, pc)
			if err != nil {
				t.Fatalf("NewSession: %v", err)
			}
			t.Cleanup(func() { cli.Close() })

			payload := make([]byte, 64<<10)
			if _, err := rand.Read(payload); err != nil {
				t.Fatal(err)
			}
			errCh := make(chan error, 1)
			go func() {
				select {
				case s := <-srv.New:
					st, err := s.Accept()
					if err != nil {
						errCh <- err
						return
					}
					buf := make([]byte, len(payload))
					if _, err := io.ReadFull(st, buf); err != nil {
						errCh <- err
						return
					}
					err = writeFull(st, buf)
					st.CloseWrite()
					errCh <- err
				case <-time.After(10 * time.Second):
					errCh <- fmt.Errorf("timed out waiting for server session")
				}
			}()
			st, err := cli.OpenStream()
			if err != nil {
				t.Fatalf("OpenStream: %v", err)
			}
			if err := writeFull(st, payload); err != nil {
				t.Fatalf("client write: %v", err)
			}
			got := make([]byte, len(payload))
			if _, err := io.ReadFull(st, got); err != nil {
				t.Fatalf("client read: %v", err)
			}
			st.CloseWrite()
			if !bytes.Equal(got, payload) {
				t.Fatal("payload mismatch")
			}
			if err := <-errCh; err != nil {
				t.Fatalf("server error: %v", err)
			}
			clients := srv.Clients()
			if len(clients) == 0 || clients[0].IP != "127.0.0.1" {
				t.Fatalf("expected client IP 127.0.0.1 from *net.TCPAddr remote, got %+v", clients)
			}
		})
		t.Run("reverse", func(t *testing.T) {
			ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: cpath, Secure: true, ProbeGuard: pgKey})
			if err != nil {
				t.Fatal(err)
			}
			pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{Path: cpath, Secure: true, ProbeGuard: pgKey})
			if err != nil {
				_ = ps.Close()
				t.Fatal(err)
			}
			runSessionRoundTrip(t, NewReverseListenIO(ps), NewReverseDialRaw(pc), key, 64<<10)
		})
	})
	t.Run("utls_chrome", func(t *testing.T) {
		const cpath = "/api/1c0849689227"
		ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: cpath, Secure: true})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewXHTTPPoolClient(ps.Addr().String(), 2, key, HTTPClientOptions{
			Path:   cpath,
			Secure: true,
			TLS:    TLSClientOptions{Fingerprint: "chrome"},
		})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 64<<10)
	})
}

func startMockCoverTLSServer(t *testing.T, domain string) (string, *atomic.Int32) {
	t.Helper()
	cert, err := SelfSignedCertDomain(domain)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	tlsLn := tls.NewListener(&countingListener{Listener: ln, hits: &hits}, &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{"h2", "http/1.1"},
		Certificates: []tls.Certificate{cert},
	})
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "REAL-COVER-SITE-OK")
		}),
	}
	go func() { _ = srv.Serve(tlsLn) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return ln.Addr().String(), &hits
}

type countingListener struct {
	net.Listener
	hits *atomic.Int32
}

func (l *countingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.hits.Add(1)
	}
	return c, err
}

type recordClientHelloConn struct {
	net.Conn
	mu       sync.Mutex
	captured []byte
	done     bool
	onDone   func([]byte)
}

func (c *recordClientHelloConn) NetConn() net.Conn { return c.Conn }

func (c *recordClientHelloConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	if !c.done {
		c.captured = append(c.captured, p...)
		if len(c.captured) >= 5 {
			recLen := int(c.captured[3])<<8 | int(c.captured[4])
			if len(c.captured) >= 5+recLen {
				rec := append([]byte(nil), c.captured[:5+recLen]...)
				c.done = true
				fn := c.onDone
				c.mu.Unlock()
				if fn != nil {
					fn(rec)
				}
				return c.Conn.Write(p)
			}
		}
	}
	c.mu.Unlock()
	return c.Conn.Write(p)
}

func TestVisionDirectAndReverse(t *testing.T) {
	key := []byte("vision-test-key-0123456789abcdef")
	t.Run("direct", func(t *testing.T) {
		coverAddr, _ := startMockCoverTLSServer(t, "cover.example.test")
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: coverAddr,
			SNI:       "cover.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewVisionPoolClient(ps.Addr().String(), 2, key, TLSClientOptions{ServerName: "cover.example.test"})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)
		fp, mode, _, ok := pc.TLSInfo()
		if !ok || fp != "chrome" || !strings.Contains(mode, "reality") {
			t.Fatalf("unexpected TLSInfo: fp=%q mode=%q ok=%v", fp, mode, ok)
		}
	})
	t.Run("reverse", func(t *testing.T) {
		coverAddr, _ := startMockCoverTLSServer(t, "cover.example.test")
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: coverAddr,
			SNI:       "cover.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewVisionPoolClient(ps.Addr().String(), 2, key, TLSClientOptions{ServerName: "cover.example.test"})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps), NewReverseDialRaw(pc), key, 128<<10)
	})
	t.Run("reality_probe_gets_real_cover_cert", func(t *testing.T) {
		coverAddr, hits := startMockCoverTLSServer(t, "cover.example.test")
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: coverAddr,
			SNI:       "vision-internal.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		cli := &http.Client{
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "cover.example.test"}},
			Timeout:   5 * time.Second,
		}
		resp, err := cli.Get("https://" + ps.Addr().String() + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
			t.Fatal("expected TLS peer certificate from cover site")
		}
		if gotCN := resp.TLS.PeerCertificates[0].Subject.CommonName; gotCN != "cover.example.test" {
			t.Fatalf("probe got cert CN %q, want real cover cert %q", gotCN, "cover.example.test")
		}
		if resp.StatusCode != http.StatusOK || string(body) != "REAL-COVER-SITE-OK" {
			t.Fatalf("unexpected cover response: %d %q", resp.StatusCode, string(body))
		}
		if hits.Load() == 0 {
			t.Fatal("expected mock cover server to receive the probed connection")
		}
	})
	t.Run("reality_replay_detected_live", func(t *testing.T) {
		coverAddr, hits := startMockCoverTLSServer(t, "cover.example.test")
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: coverAddr,
			SNI:       "cover.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		capturedCh := make(chan []byte, 1)
		var capOnce sync.Once
		pc, err := NewVisionPoolClient(ps.Addr().String(), 1, key, TLSClientOptions{
			ServerName: "cover.example.test",
			DialHook: func(c net.Conn) (net.Conn, error) {
				return &recordClientHelloConn{
					Conn: c,
					onDone: func(rec []byte) {
						capOnce.Do(func() { capturedCh <- rec })
					},
				}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		var chBytes []byte
		select {
		case chBytes = <-capturedCh:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out capturing ClientHello")
		}
		deadline := time.Now().Add(5 * time.Second)
		for pc.Conns() == 0 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if pc.Conns() == 0 {
			t.Fatal("initial Vision client failed to connect")
		}
		before := hits.Load()
		rc, err := net.DialTimeout("tcp", ps.Addr().String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		_ = rc.SetDeadline(time.Now().Add(3 * time.Second))
		if err := writeFull(rc, chBytes); err != nil {
			t.Fatal(err)
		}
		// Expect server to forward the replayed ClientHello to the cover TLS server (which answers with ServerHello).
		var resp [5]byte
		if _, err := io.ReadFull(rc, resp[:]); err != nil {
			t.Fatalf("expected cover response on replayed ClientHello: %v", err)
		}
		if resp[0] != 0x16 {
			t.Fatalf("expected TLS record (0x16) from cover site on replay, got 0x%02x", resp[0])
		}
		if hits.Load() <= before {
			t.Fatalf("expected mock cover server hit count to increase on replay (before=%d after=%d)", before, hits.Load())
		}
	})
	t.Run("reality_fragmented_small_ch", func(t *testing.T) {
		coverAddr, _ := startMockCoverTLSServer(t, "cover.example.test")
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: coverAddr,
			SNI:       "cover.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewVisionPoolClient(ps.Addr().String(), 2, key, TLSClientOptions{
			ServerName: "cover.example.test",
			Frag:       -1,
			NoPQ:       true,
		})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 64<<10)
	})
	t.Run("reality_non_tls_probe_forwarded", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		gotCh := make(chan string, 1)
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					defer c.Close()
					_ = c.SetDeadline(time.Now().Add(3 * time.Second))
					var got bytes.Buffer
					buf := make([]byte, 64)
					for !bytes.Contains(got.Bytes(), []byte("\r\n\r\n")) {
						n, err := c.Read(buf)
						if n > 0 {
							if got.Len() == 0 && buf[0] == 0x16 {
								// Ignore TLS post-handshake probe from EnsurePostHandshakeDetected.
								return
							}
							got.Write(buf[:n])
						}
						if err != nil {
							break
						}
					}
					if bytes.HasPrefix(got.Bytes(), []byte("GET /probe")) {
						gotCh <- got.String()
						_, _ = io.WriteString(c, "PLAIN-COVER-REPLY")
					}
				}(c)
			}
		}()
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: ln.Addr().String(),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		c, err := net.DialTimeout("tcp", ps.Addr().String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		const req = "GET /probe HTTP/1.0\r\n\r\n"
		if err := writeFull(c, []byte(req)); err != nil {
			t.Fatal(err)
		}
		gotReq := <-gotCh
		if gotReq != req {
			t.Fatalf("cover received %q, want %q", gotReq, req)
		}
		reply, _ := io.ReadAll(c)
		if string(reply) != "PLAIN-COVER-REPLY" {
			t.Fatalf("probe received %q, want %q", string(reply), "PLAIN-COVER-REPLY")
		}
	})
	t.Run("reality_sessionid_crypto", func(t *testing.T) {
		priv1, pub1, sid1, err := xtlsreality.DeriveKeysFromPSK(key)
		if err != nil {
			t.Fatal(err)
		}
		priv2, pub2, sid2, err := xtlsreality.DeriveKeysFromPSK(key)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(priv1.Bytes(), priv2.Bytes()) || !bytes.Equal(pub1, pub2) || sid1 != sid2 {
			t.Fatal("DeriveKeysFromPSK not deterministic")
		}
		_, wrongPub, wrongSID, err := xtlsreality.DeriveKeysFromPSK([]byte("wrong-key-0123456789abcdefghijkl"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(pub1, wrongPub) || sid1 == wrongSID {
			t.Fatal("distinct PSKs produced identical REALITY credentials")
		}
		names := xtlsreality.ServerNamesFor("127.0.0.1:443", "cover.example.test", DefaultVisionSNI)
		if !names["cover.example.test"] {
			t.Fatalf("expected cover.example.test in ServerNames, got %+v", names)
		}
		// Wrong-PSK client must fail against authentic XTLS REALITY server and hit cover fallback.
		coverAddr, hits := startMockCoverTLSServer(t, "cover.example.test")
		ps, err := NewVisionPoolServerOptions("127.0.0.1:0", key, VisionServerOptions{
			CoverAddr: coverAddr,
			SNI:       "cover.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		pc, err := NewVisionPoolClient(ps.Addr().String(), 1, []byte("wrong-key-0123456789abcdefghijkl"), TLSClientOptions{
			ServerName: "cover.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		time.Sleep(400 * time.Millisecond)
		if pc.Conns() != 0 {
			t.Fatal("wrong PSK Vision client connected to REALITY server")
		}
		if hits.Load() == 0 {
			t.Fatal("expected wrong PSK client to be transparently forwarded to cover server")
		}
	})
	t.Run("vision_cover_addr", func(t *testing.T) {
		cases := []struct {
			decoy, sni, want string
		}{
			{"https://example.com", "", "example.com:443"},
			{"https://example.com:8443/path", "", "example.com:8443"},
			{"http://example.com", "", "example.com:80"},
			{"example.com", "", "example.com:443"},
			{"example.com:443", "", "example.com:443"},
			{"", "custom.example", "custom.example:443"},
			{"", "custom.example:9443", "custom.example:9443"},
			{"", "", DefaultVisionSNI + ":443"},
		}
		for _, tc := range cases {
			if got := VisionCoverAddr(tc.decoy, tc.sni); got != tc.want {
				t.Fatalf("VisionCoverAddr(%q, %q) = %q, want %q", tc.decoy, tc.sni, got, tc.want)
			}
		}
	})
	t.Run("splash_to_direct", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c1.Close()
		defer c2.Close()
		vc1, vc2 := newVisionPadConn(c1), newVisionPadConn(c2)
		go func() {
			for i := 0; i < visionSplashRecs+4; i++ {
				msg := bytes.Repeat([]byte{byte('a' + i)}, 32)
				if _, err := vc1.Write(msg); err != nil {
					return
				}
			}
		}()
		for i := 0; i < visionSplashRecs+4; i++ {
			got := make([]byte, 32)
			if _, err := io.ReadFull(vc2, got); err != nil {
				t.Fatalf("record %d: %v", i, err)
			}
			want := bytes.Repeat([]byte{byte('a' + i)}, 32)
			if !bytes.Equal(got, want) {
				t.Fatalf("record %d mismatch", i)
			}
		}
		if !vc1.wDirect || !vc2.rDirect {
			t.Fatalf("expected direct passthrough after %d records: wDirect=%v rDirect=%v", visionSplashRecs, vc1.wDirect, vc2.rDirect)
		}
	})
	t.Run("probe_decoy_fallback", func(t *testing.T) {
		ps, err := NewVisionPoolServer("127.0.0.1:0", key, "", "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		cli := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second}
		resp, err := cli.Get("https://" + ps.Addr().String() + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Welcome to nginx!") {
			t.Fatalf("expected nginx welcome decoy, got %d %q", resp.StatusCode, string(body))
		}
	})
}

func TestChameleonDirectReverseAndAllCovers(t *testing.T) {
	key := []byte("chameleon-key-0123456789abcdef01")
	t.Run("direct", func(t *testing.T) {
		ps, err := NewChameleonPoolServer("127.0.0.1:0", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewChameleonPoolClient(ps.Addr().String(), 3, key, StealthClientOptions{})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, pc, ps, key, 128<<10)
	})
	t.Run("reverse", func(t *testing.T) {
		ps, err := NewChameleonPoolServer("127.0.0.1:0", key, nil)
		if err != nil {
			t.Fatal(err)
		}
		pc, err := NewChameleonPoolClient(ps.Addr().String(), 3, key, StealthClientOptions{})
		if err != nil {
			_ = ps.Close()
			t.Fatal(err)
		}
		runSessionRoundTrip(t, NewReverseListenIO(ps), NewReverseDialRaw(pc), key, 128<<10)
	})
	t.Run("all_three_covers_one_port", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		cl, err := newChameleonListener(ln, key)
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		keys, err := deriveStealthKeys(key)
		if err != nil {
			t.Fatal(err)
		}
		tbl := newSudokuTable(key)

		for _, cover := range []int{chamCoverStealth, chamCoverSudoku, chamCoverHTTP} {
			raw, err := net.DialTimeout("tcp", cl.Addr().String(), 2*time.Second)
			if err != nil {
				t.Fatalf("cover %d dial: %v", cover, err)
			}
			errCh := make(chan error, 1)
			go func() {
				sc, err := cl.Accept()
				if err != nil {
					errCh <- err
					return
				}
				defer sc.Close()
				buf := make([]byte, 32)
				if _, err := io.ReadFull(sc, buf); err != nil {
					errCh <- err
					return
				}
				_, err = sc.Write(buf)
				errCh <- err
			}()
			cc, err := dialChameleonCover(raw, keys, tbl, key, cover)
			if err != nil {
				_ = raw.Close()
				t.Fatalf("cover %d handshake: %v", cover, err)
			}
			want := bytes.Repeat([]byte{byte(0x30 + cover)}, 32)
			if _, err := cc.Write(want); err != nil {
				_ = cc.Close()
				t.Fatalf("cover %d write: %v", cover, err)
			}
			got := make([]byte, 32)
			if _, err := io.ReadFull(cc, got); err != nil {
				_ = cc.Close()
				t.Fatalf("cover %d read: %v", cover, err)
			}
			_ = cc.Close()
			if !bytes.Equal(got, want) {
				t.Fatalf("cover %d echo mismatch", cover)
			}
			if err := <-errCh; err != nil {
				t.Fatalf("cover %d server: %v", cover, err)
			}
		}
		// Invalid HTTP probe gets realistic 404 nginx response.
		raw, err := net.DialTimeout("tcp", cl.Addr().String(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		_ = raw.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = raw.Write([]byte("GET /missing HTTP/1.1\r\nHost: example.com\r\n\r\n"))
		resp, _ := io.ReadAll(raw)
		if !strings.Contains(string(resp), "404 Not Found") {
			t.Fatalf("expected nginx 404 on invalid chameleon HTTP probe, got %q", string(resp))
		}
	})
}

func TestValidateBondLegsShapedDown(t *testing.T) {
	for _, legs := range [][]string{
		{"openvpn-dco:up", "srtp-direct:down"},
		{"tcp:up", "vxlan:down"},
		{"stealth:up", "geneve:down"},
		{"vision:up", "xfrm-ipsec:down"},
		{"udp:up", "etherip:down"},
	} {
		if r := ValidateBondLegs(legs); r != "" {
			t.Fatalf("ValidateBondLegs(%v) refused unexpectedly: %s", legs, r)
		}
	}
	if r := ValidateBondLegs([]string{"tcp:up", "tls:down"}); r == "" {
		t.Fatal("expected tcp:up+tls:down to be refused")
	}
}

func TestShapedUDPAsymmetricBond(t *testing.T) {
	key := []byte("shaped-bond-key-0123456789abcdef")
	upSrv, err := NewShapedUDPServer("openvpn-dco", "127.0.0.1:0", key)
	if err != nil {
		t.Fatal(err)
	}
	downSrv, err := NewShapedUDPServer("srtp-direct", "127.0.0.1:0", key)
	if err != nil {
		_ = upSrv.Close()
		t.Fatal(err)
	}
	upCli, err := NewShapedUDPClient("openvpn-dco", upSrv.u.c.LocalAddr().String(), key)
	if err != nil {
		_ = upSrv.Close()
		_ = downSrv.Close()
		t.Fatal(err)
	}
	downCli, err := NewShapedUDPClient("srtp-direct", downSrv.u.c.LocalAddr().String(), key)
	if err != nil {
		_ = upCli.Close()
		_ = upSrv.Close()
		_ = downSrv.Close()
		t.Fatal(err)
	}
	bCli, err := NewBondIO([]PacketIO{upCli, downCli}, BondOptions{Names: []string{"openvpn-dco:up", "srtp-direct:down"}})
	if err != nil {
		_ = upCli.Close()
		_ = downCli.Close()
		_ = upSrv.Close()
		_ = downSrv.Close()
		t.Fatal(err)
	}
	bSrv := NewMultiRaw([]string{"openvpn-dco:up", "srtp-direct:down"}, []RawIO{upSrv, downSrv})
	runSessionRoundTrip(t, bCli, bSrv, key, 64<<10)
}

func benchPipePair(b *testing.B, mk func(net.Conn, net.Conn) (io.WriteCloser, io.ReadCloser)) {
	b.Helper()
	const chunk = 16384
	src := make([]byte, chunk)
	dst := make([]byte, chunk)
	c1, c2 := net.Pipe()
	w, r := mk(c1, c2)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, err := r.Read(dst); err != nil {
				return
			}
		}
	}()
	b.SetBytes(chunk)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := w.Write(src); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	_ = w.Close()
	_ = r.Close()
	<-done
}

func BenchmarkStealthThroughput(b *testing.B) {
	key := []byte("bench-stealth-key-0123456789abcd")
	keys, _ := deriveStealthKeys(key)
	benchPipePair(b, func(c1, c2 net.Conn) (io.WriteCloser, io.ReadCloser) {
		ch := make(chan *stealthConn, 1)
		go func() {
			sc, _ := stealthServerHandshake(c2, keys, false)
			ch <- sc
		}()
		cc, err := stealthClientHandshake(c1, keys, false)
		if err != nil {
			b.Fatal(err)
		}
		return cc, <-ch
	})
}

func BenchmarkSudokuThroughput(b *testing.B) {
	key := []byte("bench-sudoku-key-0123456789abcde")
	keys, _ := deriveStealthKeys(key)
	tbl := newSudokuTable(key)
	benchPipePair(b, func(c1, c2 net.Conn) (io.WriteCloser, io.ReadCloser) {
		ch := make(chan *stealthConn, 1)
		go func() {
			sc, _ := stealthServerHandshake(newSudokuConn(c2, tbl), keys, true)
			ch <- sc
		}()
		cc, err := stealthClientHandshake(newSudokuConn(c1, tbl), keys, true)
		if err != nil {
			b.Fatal(err)
		}
		return cc, <-ch
	})
}

func BenchmarkVisionThroughput(b *testing.B) {
	benchPipePair(b, func(c1, c2 net.Conn) (io.WriteCloser, io.ReadCloser) {
		return newVisionPadConn(c1), newVisionPadConn(c2)
	})
}

func BenchmarkChameleonThroughput(b *testing.B) {
	key := []byte("bench-chameleon-key-0123456789ab")
	keys, _ := deriveStealthKeys(key)
	tbl := newSudokuTable(key)
	benchPipePair(b, func(c1, c2 net.Conn) (io.WriteCloser, io.ReadCloser) {
		ch := make(chan *stealthConn, 1)
		go func() {
			var peek [chamSniffLen]byte
			io.ReadFull(c2, peek[:])
			pc := &prefixConn{Conn: c2, prefix: peek[:]}
			hc, _ := chameleonHTTPServerPreface(pc, key)
			sc, _ := stealthServerHandshake(hc, keys, false)
			ch <- sc
		}()
		cc, err := dialChameleonCover(c1, keys, tbl, key, chamCoverHTTP)
		if err != nil {
			b.Fatal(err)
		}
		return cc, <-ch
	})
}

func BenchmarkXHTTPThroughput(b *testing.B) {
	key := []byte("bench-xhttp-key-0123456789abcdef")
	ps, err := NewXHTTPPoolServer("127.0.0.1:0", key, HTTPServerOptions{Path: "/api/sync", Secure: true})
	if err != nil {
		b.Fatal(err)
	}
	defer ps.Close()
	pc, err := NewXHTTPPoolClient(ps.Addr().String(), 1, key, HTTPClientOptions{Path: "/api/sync", Secure: true})
	if err != nil {
		b.Fatal(err)
	}
	defer pc.Close()
	srv := NewServer(Config{Key: key, Server: true}, ps)
	defer srv.Close()
	cli, err := NewSession(Config{Key: key, SID: 0xbeef}, pc)
	if err != nil {
		b.Fatal(err)
	}
	defer cli.Close()
	const chunk = 16384
	buf := make([]byte, chunk)
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case s, ok := <-srv.New:
			if !ok || s == nil {
				return
			}
			st, err := s.Accept()
			if err != nil {
				return
			}
			io.Copy(io.Discard, st)
		case <-stop:
		}
	}()
	st, err := cli.OpenStream()
	if err != nil {
		close(stop)
		b.Fatal(err)
	}
	b.SetBytes(chunk)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.Write(buf); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	st.CloseWrite()
	close(stop)
	cli.Close()
	srv.Close()
	<-done
}
