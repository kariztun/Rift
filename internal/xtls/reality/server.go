// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Server wrapper around github.com/xtls/reality for Rift's vision carrier.
// Provides CloseWritePrefixConn (safe ClientHello replay satisfying
// reality.CloseWriteConn) and fast bounded post-handshake ticket detection so
// authenticated handshakes never stall waiting for upstream's 5 s sleep.

package reality

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
	goreality "github.com/xtls/reality"
)

const (
	defaultMaxTimeDiff  = 5 * time.Minute
	defaultDialTimeout  = 5 * time.Second
	detectDialTimeout   = 2500 * time.Millisecond
	detectFirstWait     = 800 * time.Millisecond
	detectTailIdle      = 150 * time.Millisecond
	detectSyncWaitLimit = 1200 * time.Millisecond
)

// ServerConfig configures an XTLS REALITY server listener.
type ServerConfig struct {
	CoverAddr   string
	ServerNames map[string]bool
	PrivateKey  *ecdh.PrivateKey
	ShortIDs    map[[8]byte]bool
	MaxTimeDiff time.Duration
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
}

// BuildRealityConfig converts ServerConfig into a *goreality.Config suitable
// for ServerHandshake and EnsurePostHandshakeDetected.
func BuildRealityConfig(cfg ServerConfig) *goreality.Config {
	dialFn := cfg.DialContext
	if dialFn == nil {
		d := &net.Dialer{Timeout: defaultDialTimeout}
		dialFn = d.DialContext
	}
	maxDiff := cfg.MaxTimeDiff
	if maxDiff <= 0 {
		maxDiff = defaultMaxTimeDiff
	}
	return &goreality.Config{
		DialContext:                 dialFn,
		Type:                        "tcp",
		Dest:                        cfg.CoverAddr,
		ServerNames:                 cfg.ServerNames,
		PrivateKey:                  cfg.PrivateKey,
		MaxTimeDiff:                 maxDiff,
		ShortIds:                    cfg.ShortIDs,
		NextProtos:                  nil,
		SessionTicketsDisabled:      true,
		DynamicRecordSizingDisabled: true,
	}
}

// ServerHandshake runs the authentic XTLS REALITY server handshake over conn.
// Unauthenticated connections are transparently mirrored/forwarded to cfg.Dest
// by github.com/xtls/reality and closed. conn must implement CloseWrite().
func ServerHandshake(ctx context.Context, conn net.Conn, cfg *goreality.Config) (*goreality.Conn, error) {
	return goreality.Server(ctx, conn, cfg)
}

// EnsurePostHandshakeDetected measures and caches the cover site's TLS 1.3
// post-handshake record lengths in goreality.GlobalPostHandshakeRecordsLens.
// Unlike upstream DetectPostHandshakeRecordsLens (which can stall for 5 s per
// connection), this bounds detection with tight deadlines and falls back to
// []int{} promptly for unreachable or self-signed mock cover servers.
func EnsurePostHandshakeDetected(cfg *goreality.Config) {
	if cfg == nil || cfg.Dest == "" || len(cfg.ServerNames) == 0 {
		return
	}
	var wg sync.WaitGroup
	for sni := range cfg.ServerNames {
		for alpn := range 3 {
			key := cfg.Dest + " " + sni + " " + strconv.Itoa(alpn)
			if _, loaded := goreality.GlobalPostHandshakeRecordsLens.LoadOrStore(key, false); loaded {
				continue
			}
			wg.Add(1)
			go func(sni string, alpn int, key string) {
				defer wg.Done()
				defer func() {
					if val, ok := goreality.GlobalPostHandshakeRecordsLens.Load(key); ok {
						if _, stillPending := val.(bool); stillPending {
							goreality.GlobalPostHandshakeRecordsLens.Store(key, []int{})
						}
					}
				}()
				detectOnePostHandshake(cfg, sni, alpn, key)
			}(sni, alpn, key)
		}
	}
	if len(cfg.ServerNames) <= 4 {
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(detectSyncWaitLimit):
		}
	}
}

func detectOnePostHandshake(cfg *goreality.Config, sni string, alpn int, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), detectDialTimeout)
	defer cancel()
	target, err := cfg.DialContext(ctx, cfg.Type, cfg.Dest)
	if err != nil {
		return
	}
	defer target.Close()
	_ = target.SetDeadline(time.Now().Add(detectDialTimeout))

	fp := utls.HelloChrome_Auto
	nextProtos := []string{"h2", "http/1.1"}
	if alpn != 2 {
		fp = utls.HelloGolang
	}
	if alpn == 1 {
		nextProtos = []string{"http/1.1"}
	}
	if alpn == 0 {
		nextProtos = nil
	}

	dc := &postHandshakeDetectConn{Conn: target, key: key}
	uc := utls.UClient(dc, &utls.Config{
		ServerName:         sni,
		InsecureSkipVerify: sni == "",
		NextProtos:         nextProtos,
	}, fp)
	if err := uc.HandshakeContext(ctx); err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, uc)
}

type postHandshakeDetectConn struct {
	net.Conn
	key     string
	ccsSent bool
}

func (c *postHandshakeDetectConn) Write(b []byte) (int, error) {
	if len(b) >= 3 && bytes.Equal(b[:3], []byte{20, 3, 3}) {
		c.ccsSent = true
	}
	return c.Conn.Write(b)
}

func (c *postHandshakeDetectConn) Read(b []byte) (int, error) {
	if !c.ccsSent {
		return c.Conn.Read(b)
	}
	var data []byte
	buf := make([]byte, 4096)
	_ = c.Conn.SetReadDeadline(time.Now().Add(detectFirstWait))
	for len(data) < 32<<10 {
		n, err := c.Conn.Read(buf)
		if n > 0 {
			data = append(data, buf[:n]...)
			_ = c.Conn.SetReadDeadline(time.Now().Add(detectTailIdle))
		}
		if err != nil {
			break
		}
	}
	var lens []int
	for len(data) >= 5 && bytes.Equal(data[:3], []byte{23, 3, 3}) {
		length := int(binary.BigEndian.Uint16(data[3:5])) + 5
		if length > len(data) {
			break
		}
		lens = append(lens, length)
		data = data[length:]
	}
	if lens == nil {
		lens = []int{}
	}
	goreality.GlobalPostHandshakeRecordsLens.Store(c.key, lens)
	return 0, io.EOF
}

// CloseWritePrefixConn replays Prefix bytes before reading from Conn while
// implementing both NetConn() and CloseWrite() as required by
// github.com/xtls/reality.Server.
type CloseWritePrefixConn struct {
	net.Conn
	Prefix []byte
}

// NetConn exposes the underlying net.Conn for socket unwrapping.
func (c *CloseWritePrefixConn) NetConn() net.Conn { return c.Conn }

// Read returns buffered prefix bytes before reading from the underlying conn.
func (c *CloseWritePrefixConn) Read(p []byte) (int, error) {
	if len(c.Prefix) > 0 {
		n := copy(p, c.Prefix)
		c.Prefix = c.Prefix[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

// CloseWrite forwards half-close to the underlying connection when supported.
func (c *CloseWritePrefixConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
