package rift

import (
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
)

// The vision carrier implements a pure-Go REALITY-style TLS 1.3 pool (no external xray binary):
//  1. ClientHello authentication: the client embeds an HMAC-authenticated, timestamped,
//     random-looking 32-byte REALITY SessionID (bound to ClientRandom + PSK) inside a uTLS
//     browser ClientHello (Chrome by default) targeting a real TLS 1.3 cover site (SNI).
//  2. Raw-TCP cover passthrough: the server sniffs the raw ClientHello before terminating TLS.
//     Any unauthenticated, malformed, non-TLS, or replayed connection is spliced raw over TCP
//     to the configured CoverAddr (default www.microsoft.com:443) so active probes receive the
//     real website's genuine CA certificate and HTTP response.
//  3. Inner mutual PSK auth + Vision-style splash padding on the first 8 records each way
//     (short records padded to 900..1400 B, long records +0..255 B), transitioning immediately
//     to zero-overhead direct passthrough.

// DefaultVisionSNI is the default real TLS 1.3 cover site used when no SNI or decoy is set.
const DefaultVisionSNI = "www.microsoft.com"

// VisionServerOptions configures a REALITY-style Vision pool server.
type VisionServerOptions struct {
	CertFile  string // optional; self-signed if empty (never shown to probes when CoverAddr != "")
	KeyFile   string
	CoverAddr string // host:port for raw-TCP REALITY passthrough (e.g. "www.microsoft.com:443")
	DecoyURL  string // optional HTTP decoy URL used only when CoverAddr == ""
	SNI       string // optional domain for internal self-signed cert CN
	CC        *TCPCC
}

const (
	visionNonceLen     = 16
	visionMACLen       = 16
	visionPadMin       = 64
	visionPadMax       = 320
	visionMaxPadAccept = 1024
	visionSplashRecs   = 8
	visionMaxChunk     = 16384
	visionShortThresh  = 900
	visionShortMin     = 900
	visionShortMax     = 1400
	visionLongPadMax   = 255
	visionFlagMore     = 0x00
	visionFlagDirect   = 0x01
	visionFrameHdrLen  = 5 // 1B flags + 2B dataLen + 2B padLen
	visionMaxPending   = 256
	visionAcceptQueue  = 64
	visionHSTimeout    = 5 * time.Second

	visionRealityVer   = byte(1)
	visionRealitySkew  = int64(300) // ±5 min clock skew window
	visionReplayTTL    = 360 * time.Second
	visionReplayMax    = 8192
	visionMaxFallback  = 128
	visionFallbackDial = 5 * time.Second
	visionFallbackMax  = 60 * time.Second
	visionFallbackIdle = 15 * time.Second
	visionCopyBufSize  = 32 << 10
)

var (
	errVisionAuth  = errors.New("vision: authentication failed")
	errVisionFrame = errors.New("vision: invalid splash frame")
	visionCopyPool = sync.Pool{New: func() any { b := make([]byte, visionCopyBufSize); return &b }}
)

// VisionCoverAddr resolves the raw TCP host:port target that unauthenticated Vision probes are
// forwarded to, preferring decoy, then sni, then DefaultVisionSNI:443.
func VisionCoverAddr(decoy, sni string) string {
	if d := strings.TrimSpace(decoy); d != "" {
		if strings.Contains(d, "://") {
			if u, err := url.Parse(d); err == nil && u.Hostname() != "" {
				p := u.Port()
				if p == "" {
					if strings.EqualFold(u.Scheme, "http") {
						p = "80"
					} else {
						p = "443"
					}
				}
				return net.JoinHostPort(u.Hostname(), p)
			}
		}
		if h, p, err := net.SplitHostPort(d); err == nil && h != "" && p != "" {
			return net.JoinHostPort(h, p)
		}
		return net.JoinHostPort(strings.Trim(d, "[]"), "443")
	}
	if s := strings.TrimSpace(sni); s != "" {
		if h, p, err := net.SplitHostPort(s); err == nil && h != "" && p != "" {
			return net.JoinHostPort(h, p)
		}
		return net.JoinHostPort(strings.Trim(s, "[]"), "443")
	}
	return net.JoinHostPort(DefaultVisionSNI, "443")
}

func visionRealityEncMask(psk, clientRandom []byte) [16]byte {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte("vision-reality-enc-v1"))
	mac.Write(clientRandom)
	var sum [sha256.Size]byte
	mac.Sum(sum[:0])
	var out [16]byte
	copy(out[:], sum[:16])
	return out
}

func visionRealityMAC(psk, clientRandom, ct []byte) [16]byte {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte("vision-reality-mac-v1"))
	mac.Write(clientRandom)
	mac.Write(ct)
	var sum [sha256.Size]byte
	mac.Sum(sum[:0])
	var out [16]byte
	copy(out[:], sum[:16])
	return out
}

func visionBuildRealitySessionID(psk, clientRandom []byte, nowUnix int64) [32]byte {
	var pt [16]byte
	pt[0] = visionRealityVer
	binary.BigEndian.PutUint32(pt[1:5], uint32(nowUnix))
	_, _ = crand.Read(pt[5:16])

	mask := visionRealityEncMask(psk, clientRandom)
	var out [32]byte
	for i := 0; i < 16; i++ {
		out[i] = pt[i] ^ mask[i]
	}
	tag := visionRealityMAC(psk, clientRandom, out[:16])
	copy(out[16:32], tag[:])
	return out
}

func visionVerifyRealitySessionID(psk, clientRandom, sessionID []byte, nowUnix int64) ([16]byte, bool) {
	var zero [16]byte
	if len(clientRandom) != 32 || len(sessionID) != 32 {
		return zero, false
	}
	want := visionRealityMAC(psk, clientRandom, sessionID[:16])
	if subtle.ConstantTimeCompare(sessionID[16:32], want[:]) != 1 {
		return zero, false
	}
	mask := visionRealityEncMask(psk, clientRandom)
	var pt [16]byte
	for i := 0; i < 16; i++ {
		pt[i] = sessionID[i] ^ mask[i]
	}
	if pt[0] != visionRealityVer {
		return zero, false
	}
	ts := int64(binary.BigEndian.Uint32(pt[1:5]))
	diff := nowUnix - ts
	if diff < -visionRealitySkew || diff > visionRealitySkew {
		return zero, false
	}
	return want, true
}

type visionReplayCache struct {
	mu   sync.Mutex
	seen map[[16]byte]time.Time
	ops  uint64
}

func newVisionReplayCache() *visionReplayCache {
	return &visionReplayCache{seen: make(map[[16]byte]time.Time)}
}

func (rc *visionReplayCache) checkAndAdd(tag [16]byte, now time.Time) bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if exp, ok := rc.seen[tag]; ok && now.Before(exp) {
		return false
	}
	if len(rc.seen) >= visionReplayMax || rc.ops&255 == 0 {
		for k, exp := range rc.seen {
			if !now.Before(exp) {
				delete(rc.seen, k)
			}
		}
	}
	rc.ops++
	for len(rc.seen) >= visionReplayMax {
		var oldestKey [16]byte
		var oldestExp time.Time
		first := true
		for k, exp := range rc.seen {
			if first || exp.Before(oldestExp) {
				oldestKey, oldestExp, first = k, exp, false
			}
		}
		if first {
			break
		}
		delete(rc.seen, oldestKey)
	}
	rc.seen[tag] = now.Add(visionReplayTTL)
	return true
}

// readVisionClientHello reads the first TLS record from a raw TCP connection without altering it.
// For non-TLS or oversized/undersized records it returns whatever bytes were read with nil
// clientRandom/sessionID so the caller can splice them untouched to the cover site.
func readVisionClientHello(c net.Conn) (rawRec, clientRandom, sessionID []byte, err error) {
	var hdr [5]byte
	n, err := io.ReadFull(c, hdr[:])
	if n == 0 {
		return nil, nil, nil, err
	}
	if n < 5 || hdr[0] != 0x16 || hdr[1] != 0x03 || hdr[2] > 0x04 {
		return hdr[:n], nil, nil, nil
	}
	recLen := int(binary.BigEndian.Uint16(hdr[3:5]))
	if recLen < 42 || recLen > 16384 {
		return hdr[:5], nil, nil, nil
	}
	rec := make([]byte, 5+recLen)
	copy(rec[:5], hdr[:])
	m, err := io.ReadFull(c, rec[5:])
	if err != nil {
		return rec[:5+m], nil, nil, err
	}
	body := rec[5:]
	if body[0] == 0x01 {
		hl := int(body[1])<<16 | int(body[2])<<8 | int(body[3])
		if hl >= 38 && 4+hl <= len(body) {
			clientRandom = body[6:38]
			sidLen := int(body[38])
			if sidLen == 32 && 39+32 <= 4+hl {
				sessionID = body[39:71]
			}
		}
	}
	return rec, clientRandom, sessionID, nil
}

func visionMAC(psk []byte, label string, nonces ...[]byte) [visionMACLen]byte {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte(label))
	for _, n := range nonces {
		mac.Write(n)
	}
	var sum [sha256.Size]byte
	mac.Sum(sum[:0])
	var out [visionMACLen]byte
	copy(out[:], sum[:visionMACLen])
	return out
}

func visionRandRange(lo, hi int) int {
	if hi <= lo {
		return lo
	}
	var b [2]byte
	crand.Read(b[:])
	v := int(binary.LittleEndian.Uint16(b[:]))
	return lo + (v % (hi - lo + 1))
}

func writeVisionHello(w io.Writer, psk []byte, label string, priorNonce []byte) ([visionNonceLen]byte, error) {
	var nonce [visionNonceLen]byte
	if _, err := crand.Read(nonce[:]); err != nil {
		return nonce, err
	}
	var proof [visionMACLen]byte
	if priorNonce != nil {
		proof = visionMAC(psk, label, priorNonce, nonce[:])
	} else {
		proof = visionMAC(psk, label, nonce[:])
	}
	padLen := visionRandRange(visionPadMin, visionPadMax)
	buf := make([]byte, visionNonceLen+visionMACLen+2+padLen)
	copy(buf[:visionNonceLen], nonce[:])
	copy(buf[visionNonceLen:visionNonceLen+visionMACLen], proof[:])
	binary.BigEndian.PutUint16(buf[visionNonceLen+visionMACLen:], uint16(padLen))
	if _, err := crand.Read(buf[visionNonceLen+visionMACLen+2:]); err != nil {
		return nonce, err
	}
	return nonce, writeFull(w, buf)
}

func visionClientHandshake(c net.Conn, psk []byte) (*visionPadConn, error) {
	_ = c.SetDeadline(time.Now().Add(visionHSTimeout))
	cNonce, err := writeVisionHello(c, psk, "vision-c2s-v1", nil)
	if err != nil {
		return nil, err
	}
	var head [visionNonceLen + visionMACLen + 2]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return nil, err
	}
	sNonce := head[:visionNonceLen]
	want := visionMAC(psk, "vision-s2c-v1", cNonce[:], sNonce)
	if subtle.ConstantTimeCompare(head[visionNonceLen:visionNonceLen+visionMACLen], want[:]) != 1 {
		return nil, errVisionAuth
	}
	padLen := int(binary.BigEndian.Uint16(head[visionNonceLen+visionMACLen:]))
	if padLen > visionMaxPadAccept {
		return nil, errVisionAuth
	}
	if padLen > 0 {
		if _, err := io.CopyN(io.Discard, c, int64(padLen)); err != nil {
			return nil, err
		}
	}
	_ = c.SetDeadline(time.Time{})
	return newVisionPadConn(c), nil
}

// visionPadConn adds random length padding to the first visionSplashRecs records each way,
// then switches permanently to zero-overhead direct Read/Write on the underlying TLS conn.
type visionPadConn struct {
	conn net.Conn

	wmu     sync.Mutex
	wCount  int
	wDirect bool
	wbuf    []byte

	rmu      sync.Mutex
	rDirect  bool
	rPending []byte
	rPadLeft int
	rNextDir bool
	rbuf     []byte
}

func newVisionPadConn(c net.Conn) *visionPadConn {
	return &visionPadConn{conn: c}
}

// NetConn lets rawTCP() unwrap visionPadConn -> *tls.Conn / *utls.UConn -> *net.TCPConn.
func (c *visionPadConn) NetConn() net.Conn { return c.conn }

func (c *visionPadConn) calcPad(dataLen int) int {
	if dataLen < visionShortThresh {
		target := visionRandRange(visionShortMin, visionShortMax)
		if target > dataLen {
			return target - dataLen
		}
		return 0
	}
	return visionRandRange(0, visionLongPadMax)
}

func (c *visionPadConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.wDirect {
		return c.conn.Write(p)
	}
	total := 0
	for len(p) > 0 && !c.wDirect {
		chunk := p
		if len(chunk) > visionMaxChunk {
			chunk = p[:visionMaxChunk]
		}
		padLen := c.calcPad(len(chunk))
		c.wCount++
		flags := byte(visionFlagMore)
		if c.wCount >= visionSplashRecs {
			flags = visionFlagDirect
			c.wDirect = true
		}
		frameLen := visionFrameHdrLen + len(chunk) + padLen
		if cap(c.wbuf) < frameLen {
			c.wbuf = make([]byte, frameLen)
		}
		buf := c.wbuf[:frameLen]
		buf[0] = flags
		binary.BigEndian.PutUint16(buf[1:3], uint16(len(chunk)))
		binary.BigEndian.PutUint16(buf[3:5], uint16(padLen))
		copy(buf[visionFrameHdrLen:], chunk)
		if padLen > 0 {
			crand.Read(buf[visionFrameHdrLen+len(chunk):])
		}
		if err := writeFull(c.conn, buf); err != nil {
			return total, err
		}
		total += len(chunk)
		p = p[len(chunk):]
	}
	if len(p) > 0 {
		n, err := c.conn.Write(p)
		total += n
		return total, err
	}
	return total, nil
}

func (c *visionPadConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if c.rDirect {
		return c.conn.Read(p)
	}
	if len(c.rPending) > 0 {
		n := copy(p, c.rPending)
		c.rPending = c.rPending[n:]
		if len(c.rPending) == 0 {
			if c.rPadLeft > 0 {
				if _, err := io.CopyN(io.Discard, c.conn, int64(c.rPadLeft)); err != nil {
					return n, err
				}
				c.rPadLeft = 0
			}
			if c.rNextDir {
				c.rDirect = true
			}
		}
		return n, nil
	}
	var hdr [visionFrameHdrLen]byte
	if _, err := io.ReadFull(c.conn, hdr[:]); err != nil {
		return 0, err
	}
	flags := hdr[0]
	dataLen := int(binary.BigEndian.Uint16(hdr[1:3]))
	padLen := int(binary.BigEndian.Uint16(hdr[3:5]))
	if dataLen > visionMaxChunk || padLen > visionShortMax+visionLongPadMax {
		return 0, errVisionFrame
	}
	isDir := (flags & visionFlagDirect) != 0
	if len(p) >= dataLen {
		if dataLen > 0 {
			if _, err := io.ReadFull(c.conn, p[:dataLen]); err != nil {
				return 0, err
			}
		}
		if padLen > 0 {
			if _, err := io.CopyN(io.Discard, c.conn, int64(padLen)); err != nil {
				return dataLen, err
			}
		}
		if isDir {
			c.rDirect = true
		}
		return dataLen, nil
	}
	if cap(c.rbuf) < dataLen {
		c.rbuf = make([]byte, dataLen)
	}
	buf := c.rbuf[:dataLen]
	if _, err := io.ReadFull(c.conn, buf); err != nil {
		return 0, err
	}
	n := copy(p, buf)
	c.rPending = buf[n:]
	c.rPadLeft = padLen
	c.rNextDir = isDir
	return n, nil
}

func (c *visionPadConn) Close() error                       { return c.conn.Close() }
func (c *visionPadConn) LocalAddr() net.Addr                { return c.conn.LocalAddr() }
func (c *visionPadConn) RemoteAddr() net.Addr               { return c.conn.RemoteAddr() }
func (c *visionPadConn) SetDeadline(t time.Time) error      { return c.conn.SetDeadline(t) }
func (c *visionPadConn) SetReadDeadline(t time.Time) error  { return c.conn.SetReadDeadline(t) }
func (c *visionPadConn) SetWriteDeadline(t time.Time) error { return c.conn.SetWriteDeadline(t) }

// prefixConn replays bytes already read during sniffing/probing before delegating to Conn.
type prefixConn struct {
	net.Conn
	prefix []byte
}

func (c *prefixConn) NetConn() net.Conn { return c.Conn }

func (c *prefixConn) Read(p []byte) (int, error) {
	if len(c.prefix) > 0 {
		n := copy(p, c.prefix)
		c.prefix = c.prefix[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

type singleConnListener struct {
	ch   chan net.Conn
	addr net.Addr
	once sync.Once
}

func newSingleConnListener(c net.Conn) *singleConnListener {
	ch := make(chan net.Conn, 1)
	ch <- c
	return &singleConnListener{ch: ch, addr: c.LocalAddr()}
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	c, ok := <-l.ch
	if !ok {
		return nil, net.ErrClosed
	}
	l.once.Do(func() { close(l.ch) })
	return c, nil
}

func (l *singleConnListener) Close() error {
	l.once.Do(func() { close(l.ch) })
	return nil
}

func (l *singleConnListener) Addr() net.Addr { return l.addr }

func serveVisionFallback(c net.Conn, decoy http.Handler) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	connDone := make(chan struct{})
	var closeOnce sync.Once
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Connection", "close")
			serveDecoyOrNginx(w, r, decoy)
		}),
		ConnState: func(_ net.Conn, st http.ConnState) {
			if st == http.StateClosed || st == http.StateHijacked {
				closeOnce.Do(func() { close(connDone) })
			}
		},
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	srv.SetKeepAlivesEnabled(false)
	_ = srv.Serve(newSingleConnListener(c))
	<-connDone
}

func visionNextDeadline(hardEnd time.Time) time.Time {
	d := time.Now().Add(visionFallbackIdle)
	if d.After(hardEnd) {
		return hardEnd
	}
	return d
}

func visionSpliceOneWay(dst, src net.Conn, hardEnd time.Time) bool {
	bp := visionCopyPool.Get().(*[]byte)
	defer visionCopyPool.Put(bp)
	buf := *bp
	for {
		_ = src.SetReadDeadline(visionNextDeadline(hardEnd))
		n, rerr := src.Read(buf)
		if n > 0 {
			_ = dst.SetWriteDeadline(visionNextDeadline(hardEnd))
			if err := writeFull(dst, buf[:n]); err != nil {
				return false
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				if cw, ok := dst.(interface{ CloseWrite() error }); ok {
					_ = cw.CloseWrite()
				}
				return true
			}
			return false
		}
	}
}

func proxyVisionCover(client net.Conn, prefix []byte, coverAddr string, fbSem chan struct{}) {
	select {
	case fbSem <- struct{}{}:
		defer func() { <-fbSem }()
	default:
		_ = client.Close()
		return
	}
	defer client.Close()
	_ = client.SetDeadline(time.Time{})

	up, err := net.DialTimeout("tcp", coverAddr, visionFallbackDial)
	if err != nil {
		return
	}
	defer up.Close()

	if len(prefix) > 0 {
		_ = up.SetWriteDeadline(time.Now().Add(visionFallbackDial))
		if err := writeFull(up, prefix); err != nil {
			return
		}
	}

	hardEnd := time.Now().Add(visionFallbackMax)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if !visionSpliceOneWay(up, client, hardEnd) {
			_ = up.Close()
			_ = client.Close()
		}
	}()
	go func() {
		defer wg.Done()
		if !visionSpliceOneWay(client, up, hardEnd) {
			_ = up.Close()
			_ = client.Close()
		}
	}()
	wg.Wait()
}

type visionListener struct {
	ln        net.Listener
	psk       []byte
	tlsCfg    *tls.Config
	coverAddr string
	decoy     http.Handler
	replay    *visionReplayCache
	fbSem     chan struct{}
	sem       chan struct{}
	accepted  chan net.Conn
	done      chan struct{}
	once      sync.Once
}

func newVisionListener(ln net.Listener, psk []byte, tlsCfg *tls.Config, coverAddr string, decoy http.Handler) *visionListener {
	vl := &visionListener{
		ln:        ln,
		psk:       append([]byte(nil), psk...),
		tlsCfg:    tlsCfg,
		coverAddr: coverAddr,
		decoy:     decoy,
		replay:    newVisionReplayCache(),
		fbSem:     make(chan struct{}, visionMaxFallback),
		sem:       make(chan struct{}, visionMaxPending),
		accepted:  make(chan net.Conn, visionAcceptQueue),
		done:      make(chan struct{}),
	}
	go vl.acceptLoop()
	return vl
}

func (l *visionListener) acceptLoop() {
	for {
		raw, err := l.ln.Accept()
		if err != nil {
			select {
			case <-l.done:
				return
			default:
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					time.Sleep(10 * time.Millisecond)
					continue
				}
				_ = l.Close()
				return
			}
		}
		select {
		case l.sem <- struct{}{}:
		default:
			_ = raw.Close()
			continue
		}
		go func(c net.Conn) {
			defer func() { <-l.sem }()
			_ = c.SetDeadline(time.Now().Add(visionHSTimeout))
			rawRec, cRand, sid, _ := readVisionClientHello(c)
			if len(rawRec) == 0 {
				_ = c.Close()
				return
			}
			now := time.Now()
			tag, authOK := visionVerifyRealitySessionID(l.psk, cRand, sid, now.Unix())
			if !authOK || !l.replay.checkAndAdd(tag, now) {
				if l.coverAddr != "" {
					proxyVisionCover(c, rawRec, l.coverAddr, l.fbSem)
					return
				}
				tc := tls.Server(&prefixConn{Conn: c, prefix: rawRec}, l.tlsCfg)
				_ = tc.SetDeadline(time.Now().Add(visionHSTimeout))
				if err := tc.Handshake(); err != nil {
					_ = tc.Close()
					return
				}
				serveVisionFallback(tc, l.decoy)
				return
			}

			tc := tls.Server(&prefixConn{Conn: c, prefix: rawRec}, l.tlsCfg)
			_ = tc.SetDeadline(time.Now().Add(visionHSTimeout))
			if err := tc.Handshake(); err != nil {
				_ = tc.Close()
				return
			}
			var head [visionNonceLen + visionMACLen + 2]byte
			if _, err := io.ReadFull(tc, head[:]); err != nil {
				_ = tc.Close()
				return
			}
			want := visionMAC(l.psk, "vision-c2s-v1", head[:visionNonceLen])
			if subtle.ConstantTimeCompare(head[visionNonceLen:visionNonceLen+visionMACLen], want[:]) != 1 {
				_ = tc.Close()
				return
			}
			padLen := int(binary.BigEndian.Uint16(head[visionNonceLen+visionMACLen:]))
			if padLen > visionMaxPadAccept {
				_ = tc.Close()
				return
			}
			if padLen > 0 {
				if _, err := io.CopyN(io.Discard, tc, int64(padLen)); err != nil {
					_ = tc.Close()
					return
				}
			}
			if _, err := writeVisionHello(tc, l.psk, "vision-s2c-v1", head[:visionNonceLen]); err != nil {
				_ = tc.Close()
				return
			}
			_ = tc.SetDeadline(time.Time{})
			vc := newVisionPadConn(tc)
			select {
			case l.accepted <- vc:
			case <-l.done:
				_ = vc.Close()
			}
		}(raw)
	}
}

func (l *visionListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.accepted:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *visionListener) Close() error {
	var err error
	l.once.Do(func() {
		close(l.done)
		err = l.ln.Close()
		for {
			select {
			case c := <-l.accepted:
				_ = c.Close()
			default:
				return
			}
		}
	})
	return err
}

func (l *visionListener) Addr() net.Addr { return l.ln.Addr() }

func visionDialUTLS(ctx context.Context, eng *tlsEngine, psk []byte, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second, LocalAddr: eng.o.LocalAddr}
	sni := eng.sniFor(addr)
	for attempt := 0; ; attempt++ {
		list := eng.ech.get(ctx, sni, eng)
		var raw net.Conn
		var err error
		if eng.dialF != nil {
			raw, err = eng.dialF(ctx, addr)
		} else {
			raw, err = d.DialContext(ctx, "tcp", addr)
		}
		if err != nil {
			return nil, err
		}
		if eng.o.DialHook != nil {
			raw, err = eng.o.DialHook(raw)
			if err != nil {
				_ = raw.Close()
				return nil, err
			}
		}
		fconn := newFragConn(raw, eng.o.Frag)
		cfg := &utls.Config{ServerName: sni, InsecureSkipVerify: !eng.o.Verify}
		if len(eng.o.PinSHA256) > 0 {
			cfg.VerifyPeerCertificate = pinVerifier(eng.o.PinSHA256)
		}
		if len(list) > 0 {
			cfg.EncryptedClientHelloConfigList = list
			if !eng.o.Verify {
				cfg.EncryptedClientHelloRejectionVerify = func(utls.ConnectionState) error { return nil }
			}
		}
		spec, err := utls.UTLSIdToSpec(eng.uid)
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		if eng.o.NoPQ {
			stripPQ(&spec)
		}
		uc := utls.UClient(fconn, cfg, utls.HelloCustom)
		if err := uc.ApplyPreset(&spec); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if len(uc.HandshakeState.Hello.Random) != 32 {
			_ = raw.Close()
			return nil, errors.New("vision: invalid uTLS ClientRandom length")
		}
		sid := visionBuildRealitySessionID(psk, uc.HandshakeState.Hello.Random, time.Now().Unix())
		uc.HandshakeState.Hello.SessionId = sid[:]
		if err := uc.BuildHandshakeState(); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if err := uc.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			if attempt == 0 && len(list) > 0 {
				var ue *utls.ECHRejectionError
				if errors.As(err, &ue) && eng.ech.rejected(sni, ue.RetryConfigList, eng) {
					continue
				}
			}
			return nil, err
		}
		accepted := uc.ConnectionState().ECHAccepted
		eng.echOn.Store(accepted)
		mode := eng.fp + "+reality"
		if accepted {
			mode += "+ech"
		}
		if eng.o.Frag != 0 {
			mode += "+frag"
		}
		eng.mode.Store(mode)
		return uc, nil
	}
}

// NewVisionPoolClient dials a REALITY-style TLS 1.3 pool with uTLS ClientHello authentication
// and Vision-style initial record padding.
func NewVisionPoolClient(peer string, conns int, psk []byte, o TLSClientOptions) (*TCPPoolClient, error) {
	if len(psk) == 0 {
		return nil, errStealthEmptyPSK
	}
	addrs, err := SplitPeers(peer)
	if err != nil {
		return nil, err
	}
	if o.ServerName == "" {
		o.ServerName = DefaultVisionSNI
	}
	if o.Fingerprint == "" || strings.EqualFold(o.Fingerprint, "go") {
		o.Fingerprint = "chrome"
	}
	eng, err := newTLSEngine(o, "")
	if err != nil {
		return nil, err
	}
	pskCopy := append([]byte(nil), psk...)
	c, err := newSlotClient(o.CC, addrs, conns, func(ctx context.Context, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		tc, err := visionDialUTLS(ctx, eng, pskCopy, addr)
		if err != nil {
			return nil, err
		}
		vc, err := visionClientHandshake(tc, pskCopy)
		if err != nil {
			_ = tc.Close()
			return nil, err
		}
		return vc, nil
	})
	if c != nil {
		c.tlsFn = eng.info
	}
	return c, err
}

// NewVisionPoolServerOptions listens on addr for REALITY-style Vision connections, forwarding
// unauthenticated, non-TLS, or replayed probes raw over TCP to o.CoverAddr (or falling back to
// o.DecoyURL / nginx pages only when o.CoverAddr is empty).
func NewVisionPoolServerOptions(addr string, psk []byte, o VisionServerOptions) (*TCPPoolServer, error) {
	if len(psk) == 0 {
		return nil, errStealthEmptyPSK
	}
	var decoy http.Handler
	var err error
	if o.CoverAddr == "" && o.DecoyURL != "" {
		if decoy, err = decoyProxy(o.DecoyURL); err != nil {
			return nil, err
		}
	}
	var cert tls.Certificate
	if o.CertFile != "" || o.KeyFile != "" {
		cert, err = tls.LoadX509KeyPair(o.CertFile, o.KeyFile)
	} else {
		domain := strings.TrimSpace(o.SNI)
		if domain == "" && o.CoverAddr != "" {
			if h, _, serr := net.SplitHostPort(o.CoverAddr); serr == nil {
				domain = strings.Trim(h, "[]")
			}
		}
		cert, err = SelfSignedCertDomain(domain)
	}
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{"h2", "http/1.1"},
		Certificates: []tls.Certificate{cert},
	}
	return newPoolServer(newVisionListener(tunedListener{ln, o.CC}, psk, tlsCfg, o.CoverAddr, decoy), o.CC), nil
}

// NewVisionPoolServer listens on addr with TLS 1.3, decoy fallback on invalid probes, and Vision padding.
func NewVisionPoolServer(addr string, psk []byte, certFile, keyFile, decoyURL string, cc *TCPCC) (*TCPPoolServer, error) {
	return NewVisionPoolServerOptions(addr, psk, VisionServerOptions{
		CertFile: certFile,
		KeyFile:  keyFile,
		DecoyURL: decoyURL,
		CC:       cc,
	})
}
