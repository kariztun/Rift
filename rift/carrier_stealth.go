package rift

import (
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/chacha20"
	"golang.org/x/crypto/hkdf"
)

// The stealth carrier wraps a TCP pool with a clean-room, PSK-authenticated,
// full-stream ChaCha20 obfuscation layer. Every byte on the wire (handshake,
// frame lengths, payloads, and small-record padding) is masked from byte 0, and
// unauthenticated connections or active probes are silently closed with zero
// bytes written back.

const (
	stealthSalt = "Rift-stealth-v1-salt"
	stealthInfo = "github.com/kariztun/rift/stealth:v1"

	stealthNonceLen             = 12
	stealthProofLen             = 16
	stealthPadMin               = 16
	stealthPadMax               = 95
	stealthHeaderLen            = 4
	stealthMaxChunk             = 16384
	stealthMaxPad               = 2048
	stealthShapeThreshold       = 256
	stealthShapePadMin          = 8
	stealthShapePadMax          = 48
	stealthSmallReadBuf         = 4096
	stealthBigReadBuf           = 65536
	stealthHandshakeTimeout     = 5 * time.Second
	stealthMaxPendingHandshakes = 256
	stealthAcceptQueue          = 64
)

var (
	errStealthEmptyPSK = errors.New("stealth: PSK must not be empty")
	errStealthAuth     = errors.New("stealth: authentication failed")
	errStealthFrame    = errors.New("stealth: invalid frame header")
)

// StealthClientOptions configures client dialing for stealth, sudoku, and chameleon pools.
type StealthClientOptions struct {
	LocalAddr net.Addr
	DialHook  func(net.Conn) (net.Conn, error)
	CC        *TCPCC
}

type stealthKeys struct {
	c2sKey  [32]byte
	s2cKey  [32]byte
	macKey  [32]byte
	padSeed uint64
}

func deriveStealthKeys(psk []byte) (stealthKeys, error) {
	var k stealthKeys
	if len(psk) == 0 {
		return k, errStealthEmptyPSK
	}
	r := hkdf.New(sha256.New, psk, []byte(stealthSalt), []byte(stealthInfo))
	var seedBuf [8]byte
	for _, dst := range [][]byte{k.c2sKey[:], k.s2cKey[:], k.macKey[:], seedBuf[:]} {
		if _, err := io.ReadFull(r, dst); err != nil {
			return stealthKeys{}, err
		}
	}
	k.padSeed = binary.BigEndian.Uint64(seedBuf[:])
	return k, nil
}

func stealthProof(macKey [32]byte, label string, nonces ...[]byte) [stealthProofLen]byte {
	mac := hmac.New(sha256.New, macKey[:])
	mac.Write([]byte(label))
	for _, n := range nonces {
		mac.Write(n)
	}
	var sum [sha256.Size]byte
	mac.Sum(sum[:0])
	var out [stealthProofLen]byte
	copy(out[:], sum[:stealthProofLen])
	return out
}

func stealthPRNGSeed(base uint64, a, b [stealthNonceLen]byte) uint64 {
	s := base ^ binary.LittleEndian.Uint64(a[:8]) ^ binary.BigEndian.Uint64(b[4:])
	if s == 0 {
		return 0x9e3779b97f4a7c15
	}
	return s
}

func xorshift64(state *uint64) uint64 {
	x := *state
	if x == 0 {
		x = 0x9e3779b97f4a7c15
	}
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	*state = x
	return x
}

func randomHandshakePadLen() (byte, error) {
	var b [1]byte
	if _, err := crand.Read(b[:]); err != nil {
		return 0, err
	}
	span := byte(stealthPadMax - stealthPadMin + 1)
	return stealthPadMin + (b[0] % span), nil
}

func writeFull(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

func buildStealthHello(cipher *chacha20.Cipher, nonce [stealthNonceLen]byte, proof [stealthProofLen]byte) ([]byte, error) {
	padLen, err := randomHandshakePadLen()
	if err != nil {
		return nil, err
	}
	buf := make([]byte, stealthNonceLen+stealthProofLen+1+int(padLen))
	copy(buf[:stealthNonceLen], nonce[:])
	body := buf[stealthNonceLen:]
	copy(body[:stealthProofLen], proof[:])
	body[stealthProofLen] = padLen
	if _, err := crand.Read(body[stealthProofLen+1:]); err != nil {
		return nil, err
	}
	cipher.XORKeyStream(body, body)
	return buf, nil
}

func readAndVerifyStealthHello(r io.Reader, key [32]byte, macKey [32]byte, label string, priorNonce []byte) ([stealthNonceLen]byte, *chacha20.Cipher, error) {
	var nonce [stealthNonceLen]byte
	var head [stealthNonceLen + stealthProofLen + 1]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nonce, nil, err
	}
	copy(nonce[:], head[:stealthNonceLen])
	rx, err := chacha20.NewUnauthenticatedCipher(key[:], nonce[:])
	if err != nil {
		return nonce, nil, err
	}
	var plain [stealthProofLen + 1]byte
	rx.XORKeyStream(plain[:], head[stealthNonceLen:])
	padLen := plain[stealthProofLen]
	if padLen < stealthPadMin || padLen > stealthPadMax {
		return nonce, nil, errStealthAuth
	}
	var expected [stealthProofLen]byte
	if priorNonce != nil {
		expected = stealthProof(macKey, label, priorNonce, nonce[:])
	} else {
		expected = stealthProof(macKey, label, nonce[:])
	}
	if subtle.ConstantTimeCompare(plain[:stealthProofLen], expected[:]) != 1 {
		return nonce, nil, errStealthAuth
	}
	var filler [stealthPadMax]byte
	if _, err := io.ReadFull(r, filler[:padLen]); err != nil {
		return nonce, nil, err
	}
	rx.XORKeyStream(filler[:padLen], filler[:padLen])
	return nonce, rx, nil
}

func stealthClientHandshake(raw net.Conn, keys stealthKeys, noPad bool) (*stealthConn, error) {
	if err := raw.SetDeadline(time.Now().Add(stealthHandshakeTimeout)); err != nil {
		return nil, err
	}
	var cNonce [stealthNonceLen]byte
	if _, err := crand.Read(cNonce[:]); err != nil {
		return nil, err
	}
	tx, err := chacha20.NewUnauthenticatedCipher(keys.c2sKey[:], cNonce[:])
	if err != nil {
		return nil, err
	}
	cProof := stealthProof(keys.macKey, "C2S", cNonce[:])
	hello, err := buildStealthHello(tx, cNonce, cProof)
	if err != nil {
		return nil, err
	}
	if err := writeFull(raw, hello); err != nil {
		return nil, err
	}
	sNonce, rx, err := readAndVerifyStealthHello(raw, keys.s2cKey, keys.macKey, "S2C", cNonce[:])
	if err != nil {
		return nil, err
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return newStealthConn(raw, tx, rx, stealthPRNGSeed(keys.padSeed, cNonce, sNonce), noPad), nil
}

func stealthServerHandshake(raw net.Conn, keys stealthKeys, noPad bool) (*stealthConn, error) {
	if err := raw.SetDeadline(time.Now().Add(stealthHandshakeTimeout)); err != nil {
		return nil, err
	}
	cNonce, rx, err := readAndVerifyStealthHello(raw, keys.c2sKey, keys.macKey, "C2S", nil)
	if err != nil {
		return nil, err
	}
	var sNonce [stealthNonceLen]byte
	if _, err := crand.Read(sNonce[:]); err != nil {
		return nil, err
	}
	tx, err := chacha20.NewUnauthenticatedCipher(keys.s2cKey[:], sNonce[:])
	if err != nil {
		return nil, err
	}
	sProof := stealthProof(keys.macKey, "S2C", cNonce[:], sNonce[:])
	reply, err := buildStealthHello(tx, sNonce, sProof)
	if err != nil {
		return nil, err
	}
	if err := writeFull(raw, reply); err != nil {
		return nil, err
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return newStealthConn(raw, tx, rx, stealthPRNGSeed(keys.padSeed, sNonce, cNonce), noPad), nil
}

type stealthConn struct {
	conn  net.Conn
	noPad bool

	wmu  sync.Mutex
	tx   *chacha20.Cipher
	rng  uint64
	wbuf []byte

	rmu         sync.Mutex
	rx          *chacha20.Cipher
	inBuf       []byte
	inPos       int
	inEnd       int
	promoteRead bool
	readErr     error
	haveHdr     bool
	hdrDataLen  int
	hdrPadLen   int
	rbuf        []byte
	pbuf        []byte
	pending     []byte
}

func newStealthConn(conn net.Conn, tx, rx *chacha20.Cipher, seed uint64, noPad bool) *stealthConn {
	return &stealthConn{
		conn:  conn,
		noPad: noPad,
		tx:    tx,
		rx:    rx,
		rng:   seed,
		inBuf: make([]byte, stealthSmallReadBuf),
	}
}

// NetConn lets rawTCP() unwrap down to the underlying *net.TCPConn.
func (c *stealthConn) NetConn() net.Conn { return c.conn }

func (c *stealthConn) nextSmallPad(n int) int {
	if c.noPad || n >= stealthShapeThreshold {
		return 0
	}
	maxPad := stealthShapeThreshold - n
	if maxPad > stealthShapePadMax {
		maxPad = stealthShapePadMax
	}
	minPad := stealthShapePadMin
	if minPad > maxPad {
		minPad = maxPad
	}
	if maxPad <= 0 {
		return 0
	}
	span := uint64(maxPad - minPad + 1)
	return minPad + int(xorshift64(&c.rng)%span)
}

func (c *stealthConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()

	origLen := len(p)
	rem := p
	for len(rem) > 0 {
		n := len(rem)
		if n > stealthMaxChunk {
			if n-stealthMaxChunk < 1024 {
				n = n / 2
			} else {
				n = stealthMaxChunk
			}
		}
		pad := c.nextSmallPad(n)
		total := stealthHeaderLen + n + pad
		if cap(c.wbuf) < total {
			c.wbuf = make([]byte, total)
		}
		frame := c.wbuf[:total]
		binary.BigEndian.PutUint16(frame[0:2], uint16(n))
		binary.BigEndian.PutUint16(frame[2:4], uint16(pad))
		copy(frame[stealthHeaderLen:stealthHeaderLen+n], rem[:n])
		padDst := frame[stealthHeaderLen+n : total]
		for i := 0; i < len(padDst); i += 8 {
			v := xorshift64(&c.rng)
			left := len(padDst) - i
			if left >= 8 {
				binary.LittleEndian.PutUint64(padDst[i:i+8], v)
			} else {
				var tmp [8]byte
				binary.LittleEndian.PutUint64(tmp[:], v)
				copy(padDst[i:], tmp[:left])
			}
		}
		c.tx.XORKeyStream(frame, frame)
		if err := writeFull(c.conn, frame); err != nil {
			return origLen - len(rem), err
		}
		rem = rem[n:]
	}
	return origLen, nil
}

func (c *stealthConn) fillInBufLocked() error {
	if c.readErr != nil {
		err := c.readErr
		c.readErr = nil
		return err
	}
	if c.promoteRead && len(c.inBuf) < stealthBigReadBuf {
		c.inBuf = make([]byte, stealthBigReadBuf)
		c.promoteRead = false
	}
	rn, err := c.conn.Read(c.inBuf)
	c.inPos = 0
	c.inEnd = rn
	if rn == len(c.inBuf) && len(c.inBuf) < stealthBigReadBuf {
		c.promoteRead = true
	}
	if err != nil {
		if rn == 0 {
			return err
		}
		c.readErr = err
	}
	return nil
}

func (c *stealthConn) readBufferedLocked(dst []byte) error {
	for len(dst) > 0 {
		if c.inPos < c.inEnd {
			n := copy(dst, c.inBuf[c.inPos:c.inEnd])
			c.inPos += n
			dst = dst[n:]
			continue
		}
		if err := c.fillInBufLocked(); err != nil {
			return err
		}
	}
	return nil
}

func (c *stealthConn) discardPadLocked(padLen int) error {
	if padLen == 0 {
		return nil
	}
	if c.inEnd-c.inPos >= padLen {
		seg := c.inBuf[c.inPos : c.inPos+padLen]
		c.rx.XORKeyStream(seg, seg)
		c.inPos += padLen
		return nil
	}
	if cap(c.pbuf) < padLen {
		c.pbuf = make([]byte, padLen)
	}
	buf := c.pbuf[:padLen]
	if err := c.readBufferedLocked(buf); err != nil {
		return err
	}
	c.rx.XORKeyStream(buf, buf)
	return nil
}

func (c *stealthConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.rmu.Lock()
	defer c.rmu.Unlock()

	written := 0
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		written = n
		if written == len(p) {
			return written, nil
		}
		// Opportunistically drain complete frames already buffered below.
	}

	for written < len(p) {
		var dataLen, padLen int
		if c.haveHdr {
			dataLen = c.hdrDataLen
			padLen = c.hdrPadLen
			c.haveHdr = false
		} else {
			if written > 0 && c.inEnd-c.inPos < stealthHeaderLen {
				return written, nil
			}
			var hdr [stealthHeaderLen]byte
			if err := c.readBufferedLocked(hdr[:]); err != nil {
				if written > 0 {
					c.readErr = err
					return written, nil
				}
				return 0, err
			}
			c.rx.XORKeyStream(hdr[:], hdr[:])
			dataLen = int(binary.BigEndian.Uint16(hdr[0:2]))
			padLen = int(binary.BigEndian.Uint16(hdr[2:4]))
			if dataLen > stealthMaxChunk || padLen > stealthMaxPad {
				return written, errStealthFrame
			}
		}

		if dataLen == 0 {
			if written > 0 && c.inEnd-c.inPos < padLen {
				c.haveHdr = true
				c.hdrDataLen = 0
				c.hdrPadLen = padLen
				return written, nil
			}
			if err := c.discardPadLocked(padLen); err != nil {
				if written > 0 {
					c.readErr = err
					return written, nil
				}
				return 0, err
			}
			continue
		}

		avail := len(p) - written
		if written > 0 {
			if avail < dataLen || c.inEnd-c.inPos < dataLen+padLen {
				c.haveHdr = true
				c.hdrDataLen = dataLen
				c.hdrPadLen = padLen
				return written, nil
			}
			dst := p[written : written+dataLen]
			copy(dst, c.inBuf[c.inPos:c.inPos+dataLen])
			c.inPos += dataLen
			c.rx.XORKeyStream(dst, dst)
			if padLen > 0 {
				padSeg := c.inBuf[c.inPos : c.inPos+padLen]
				c.rx.XORKeyStream(padSeg, padSeg)
				c.inPos += padLen
			}
			written += dataLen
			continue
		}

		if avail >= dataLen {
			dst := p[:dataLen]
			if err := c.readBufferedLocked(dst); err != nil {
				return 0, err
			}
			c.rx.XORKeyStream(dst, dst)
			if err := c.discardPadLocked(padLen); err != nil {
				return 0, err
			}
			written = dataLen
			continue
		}

		if cap(c.rbuf) < dataLen {
			c.rbuf = make([]byte, dataLen)
		}
		dst := c.rbuf[:dataLen]
		if err := c.readBufferedLocked(dst); err != nil {
			return 0, err
		}
		c.rx.XORKeyStream(dst, dst)
		if err := c.discardPadLocked(padLen); err != nil {
			return 0, err
		}
		n := copy(p, dst)
		c.pending = dst[n:]
		return n, nil
	}
	return written, nil
}

func (c *stealthConn) Close() error                       { return c.conn.Close() }
func (c *stealthConn) LocalAddr() net.Addr                { return c.conn.LocalAddr() }
func (c *stealthConn) RemoteAddr() net.Addr               { return c.conn.RemoteAddr() }
func (c *stealthConn) SetDeadline(t time.Time) error      { return c.conn.SetDeadline(t) }
func (c *stealthConn) SetReadDeadline(t time.Time) error  { return c.conn.SetReadDeadline(t) }
func (c *stealthConn) SetWriteDeadline(t time.Time) error { return c.conn.SetWriteDeadline(t) }

type stealthListener struct {
	ln       net.Listener
	keys     stealthKeys
	wrap     func(net.Conn) net.Conn
	noPad    bool
	sem      chan struct{}
	accepted chan net.Conn
	done     chan struct{}
	once     sync.Once
}

func newStealthListener(ln net.Listener, key []byte, wrap func(net.Conn) net.Conn, noPad bool) (*stealthListener, error) {
	keys, err := deriveStealthKeys(key)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	sl := &stealthListener{
		ln:       ln,
		keys:     keys,
		wrap:     wrap,
		noPad:    noPad,
		sem:      make(chan struct{}, stealthMaxPendingHandshakes),
		accepted: make(chan net.Conn, stealthAcceptQueue),
		done:     make(chan struct{}),
	}
	go sl.acceptLoop()
	return sl, nil
}

func (l *stealthListener) acceptLoop() {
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
			wrapped := c
			if l.wrap != nil {
				wrapped = l.wrap(c)
			}
			sc, err := stealthServerHandshake(wrapped, l.keys, l.noPad)
			if err != nil {
				_ = wrapped.Close()
				return
			}
			select {
			case l.accepted <- sc:
			case <-l.done:
				_ = sc.Close()
			}
		}(raw)
	}
}

func (l *stealthListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.accepted:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *stealthListener) Close() error {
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

func (l *stealthListener) Addr() net.Addr { return l.ln.Addr() }

func newWrappedStealthPoolClient(peer string, conns int, key []byte, opt StealthClientOptions, wrap func(net.Conn) net.Conn, noPad bool) (*TCPPoolClient, error) {
	keys, err := deriveStealthKeys(key)
	if err != nil {
		return nil, err
	}
	addrs, err := SplitPeers(peer)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 5 * time.Second, LocalAddr: opt.LocalAddr}
	return newSlotClient(opt.CC, addrs, conns, func(ctx context.Context, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		raw, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		tunePoolSocket(raw, opt.CC)
		if opt.DialHook != nil {
			hooked, err := opt.DialHook(raw)
			if err != nil {
				_ = raw.Close()
				return nil, err
			}
			raw = hooked
		}
		wrapped := raw
		if wrap != nil {
			wrapped = wrap(raw)
		}
		sc, err := stealthClientHandshake(wrapped, keys, noPad)
		if err != nil {
			_ = wrapped.Close()
			return nil, err
		}
		return sc, nil
	})
}

// NewStealthPoolClient dials a TCP pool wrapped in the clean-room stealth layer.
func NewStealthPoolClient(peer string, conns int, key []byte, opt StealthClientOptions) (*TCPPoolClient, error) {
	return newWrappedStealthPoolClient(peer, conns, key, opt, nil, false)
}

// NewStealthPoolServer listens on addr for stealth pool connections.
func NewStealthPoolServer(addr string, key []byte, cc *TCPCC) (*TCPPoolServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	sln, err := newStealthListener(tunedListener{ln, cc}, key, nil, false)
	if err != nil {
		return nil, err
	}
	return newPoolServer(sln, cc), nil
}
