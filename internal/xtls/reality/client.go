// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Adapted from Project X (XTLS/Xray-core v26.12.22),
// transport/internet/reality/reality.go.
// Customized for Rift: removes unsafe/reflect peer-cert access and SpiderX
// background crawling, fails closed unless the server proves ownership of the
// X25519 private key via the REALITY Ed25519 HMAC certificate signature, and
// guarantees the ClientHello preset carries X25519MLKEM768 as required by
// github.com/xtls/reality.

package reality

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"
)

// DefaultClientVersion matches the Xray-core v26.12.22 version stamp encoded
// into the REALITY SessionID plaintext.
var DefaultClientVersion = [3]byte{26, 12, 22}

// ClientConfig configures an authentic XTLS REALITY client handshake.
type ClientConfig struct {
	ServerName  string
	PublicKey   []byte
	ShortID     [8]byte
	Fingerprint string
	Version     [3]byte
	Now         func() time.Time // optional clock seam for tests
}

// UConn wraps an authenticated XTLS REALITY client *utls.UConn and implements
// NetConn() so Rift's rawTCP() unwraps down to *net.TCPConn.
type UConn struct {
	*utls.UConn
	serverName string
	authKey    []byte
	verified   bool
	fp         string
}

// NetConn exposes the wrapped uTLS connection for socket unwrapping.
func (c *UConn) NetConn() net.Conn { return c.UConn }

// Close closes the underlying transport socket directly to avoid stalling on
// close_notify during tunnel teardown.
func (c *UConn) Close() error {
	if c.UConn != nil {
		if nc := c.UConn.NetConn(); nc != nil {
			return nc.Close()
		}
		return c.UConn.Close()
	}
	return nil
}

// Verified reports whether the server returned a valid REALITY HMAC-signed
// Ed25519 certificate bound to this handshake's X25519 shared secret.
func (c *UConn) Verified() bool { return c.verified }

// Fingerprint returns the effective uTLS browser preset name used.
func (c *UConn) Fingerprint() string { return c.fp }

func (c *UConn) verifyPeerCertificate(rawCerts [][]byte, _ [][]*x509.Certificate) error {
	if len(rawCerts) == 0 || len(c.authKey) == 0 {
		return errors.New("reality: missing peer certificate or auth key")
	}
	cert, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return fmt.Errorf("reality: parse peer certificate: %w", err)
	}
	pub, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return errors.New("reality: peer returned non-REALITY certificate (possible probe hijack or MITM)")
	}
	h := hmac.New(sha512.New, c.authKey)
	h.Write(pub)
	if !hmac.Equal(h.Sum(nil), cert.Signature) {
		return errors.New("reality: certificate HMAC verification failed")
	}
	c.verified = true
	return nil
}

func specHasMLKEM(spec *utls.ClientHelloSpec) bool {
	if spec == nil {
		return false
	}
	for _, ext := range spec.Extensions {
		ks, ok := ext.(*utls.KeyShareExtension)
		if !ok {
			continue
		}
		for _, share := range ks.KeyShares {
			if share.Group == utls.X25519MLKEM768 {
				return true
			}
		}
	}
	return false
}

// resolvePreset returns a uTLS ClientHelloSpec that is accepted by
// github.com/xtls/reality (which requires X25519MLKEM768 in KeyShares).
// Presets in uTLS v1.8.2 that lack X25519MLKEM768 transparently fall back
// to HelloChrome_Auto (Chrome 133).
func resolvePreset(fp string) (utls.ClientHelloSpec, string, error) {
	name := strings.ToLower(strings.TrimSpace(fp))
	var id utls.ClientHelloID
	switch name {
	case "firefox":
		id = utls.HelloFirefox_Auto
	case "safari":
		id = utls.HelloSafari_Auto
	case "edge":
		id = utls.HelloEdge_Auto
	default:
		name = "chrome"
		id = utls.HelloChrome_Auto
	}
	spec, err := utls.UTLSIdToSpec(id)
	if err == nil && specHasMLKEM(&spec) {
		return spec, name, nil
	}
	spec, err = utls.UTLSIdToSpec(utls.HelloChrome_Auto)
	if err != nil {
		return utls.ClientHelloSpec{}, "", err
	}
	return spec, "chrome", nil
}

// UClient performs an authentic XTLS REALITY TLS 1.3 client handshake over raw.
// It closes raw on error or if the server does not authenticate as REALITY.
func UClient(ctx context.Context, raw net.Conn, cfg ClientConfig) (*UConn, error) {
	if len(cfg.PublicKey) != 32 {
		_ = raw.Close()
		return nil, fmt.Errorf("reality: public key must be 32 bytes, got %d", len(cfg.PublicKey))
	}
	serverPub, err := ecdh.X25519().NewPublicKey(cfg.PublicKey)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("reality: invalid X25519 public key: %w", err)
	}
	spec, effectiveFP, err := resolvePreset(cfg.Fingerprint)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	ver := cfg.Version
	if ver == ([3]byte{}) {
		ver = DefaultClientVersion
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	uConn := &UConn{
		serverName: cfg.ServerName,
		fp:         effectiveFP,
	}
	utlsCfg := &utls.Config{
		DynamicRecordSizingDisabled: true,
		VerifyPeerCertificate:       uConn.verifyPeerCertificate,
		ServerName:                  cfg.ServerName,
		InsecureSkipVerify:          true,
		SessionTicketsDisabled:      true,
	}
	uConn.UConn = utls.UClient(raw, utlsCfg, utls.HelloCustom)
	if err := uConn.ApplyPreset(&spec); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("reality: apply uTLS preset: %w", err)
	}
	if err := uConn.BuildHandshakeState(); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("reality: build handshake state: %w", err)
	}

	hello := uConn.HandshakeState.Hello
	if len(hello.Random) != 32 || len(hello.Raw) < 71 || hello.Raw[38] != 32 {
		_ = raw.Close()
		return nil, errors.New("reality: unexpected ClientHello layout for SessionID sealing")
	}

	hello.SessionId = make([]byte, 32)
	// Clear the 32-byte SessionID field inside hello.Raw before sealing so the
	// AES-GCM AAD matches github.com/xtls/reality's verification.
	copy(hello.Raw[39:71], hello.SessionId)

	hello.SessionId[0] = ver[0]
	hello.SessionId[1] = ver[1]
	hello.SessionId[2] = ver[2]
	hello.SessionId[3] = 0 // reserved
	binary.BigEndian.PutUint32(hello.SessionId[4:8], uint32(nowFn().Unix()))
	copy(hello.SessionId[8:16], cfg.ShortID[:])

	keys := uConn.HandshakeState.State13.KeyShareKeys
	if keys == nil {
		_ = raw.Close()
		return nil, errors.New("reality: uTLS preset did not generate TLS 1.3 key shares")
	}
	ecdhe := keys.Ecdhe
	if ecdhe == nil {
		ecdhe = keys.MlkemEcdhe
	}
	if ecdhe == nil {
		_ = raw.Close()
		return nil, errors.New("reality: uTLS preset lacks X25519 / X25519MLKEM768 key share")
	}

	sharedKey, err := ecdhe.ECDH(serverPub)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("reality: X25519 ECDH failed: %w", err)
	}
	authKey, err := hkdf.Key(sha256.New, sharedKey, hello.Random[:20], "REALITY", 32)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("reality: HKDF failed: %w", err)
	}
	uConn.authKey = authKey

	block, err := aes.NewCipher(authKey)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	aead.Seal(hello.SessionId[:0], hello.Random[20:], hello.SessionId[:16], hello.Raw)
	copy(hello.Raw[39:71], hello.SessionId)

	if err := uConn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if !uConn.verified {
		_ = raw.Close()
		return nil, errors.New("reality: server certificate was not REALITY-verified")
	}
	return uConn, nil
}
