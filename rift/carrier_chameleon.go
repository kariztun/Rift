package rift

import (
	"bufio"
	"bytes"
	"context"
	crand "crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The chameleon carrier is a clean-room MIT polymorphic cover rotator on a single port.
// Each new pool connection picks one of three covers at random:
//   - Cover 0 (stealth):   full-stream ChaCha20 obfuscation from byte 0
//   - Cover 1 (sudoku):    key-derived printable-ASCII low-entropy codec + stealth
//   - Cover 2 (http-mask): realistic HTTP/1.1 request/response preface + stealth
// The server sniffs the first 32 bytes (with zero plaintext cover-ID byte) and dispatches
// to the matching decoder. Invalid HTTP probes receive a realistic nginx 404 page; invalid
// stealth/sudoku probes are silently closed with zero bytes written back.

const (
	chamCoverStealth = 0
	chamCoverSudoku  = 1
	chamCoverHTTP    = 2
	chamSniffLen     = 32
	chamMaxPending   = 256
	chamAcceptQueue  = 64
	chamRotateEvery  = 5 * time.Minute
)

var errChameleonHTTP = errors.New("chameleon: http preface rejected")

type chamBufConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *chamBufConn) NetConn() net.Conn { return c.Conn }

func (c *chamBufConn) Read(p []byte) (int, error) { return c.br.Read(p) }

func chameleonHTTPToken(psk []byte, nonce string) string {
	m := visionMAC(psk, "cham-http-v1:"+nonce)
	return hex.EncodeToString(m[:])
}

func chameleonRandCover() int {
	var b [1]byte
	crand.Read(b[:])
	return int(b[0]) % 3
}

func chameleonHTTPClientPreface(raw net.Conn, psk []byte) error {
	_ = raw.SetDeadline(time.Now().Add(stealthHandshakeTimeout))
	var nb [8]byte
	crand.Read(nb[:])
	nonce := hex.EncodeToString(nb[:])
	tok := chameleonHTTPToken(psk, nonce)
	host := randomHost()
	req := fmt.Sprintf(
		"POST /api/v1/sync/%s HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nContent-Type: application/octet-stream\r\nX-Request-Id: %s\r\nConnection: keep-alive\r\n\r\n",
		nonce, host, xhttpUserAgent, tok,
	)
	if err := writeFull(raw, []byte(req)); err != nil {
		return err
	}
	br := bufio.NewReaderSize(raw, 512)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.HasPrefix(statusLine, "HTTP/1.1 200") {
		return errChameleonHTTP
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	_ = raw.SetDeadline(time.Time{})
	return nil
}

func chameleonHTTPServerPreface(pc net.Conn, psk []byte) (net.Conn, error) {
	_ = pc.SetDeadline(time.Now().Add(stealthHandshakeTimeout))
	br := bufio.NewReaderSize(pc, 4096)
	req, err := http.ReadRequest(br)
	if err != nil {
		return nil, err
	}
	const pfx = "/api/v1/sync/"
	ok := req.Method == http.MethodPost && strings.HasPrefix(req.URL.Path, pfx)
	nonce := strings.TrimPrefix(req.URL.Path, pfx)
	if ok && len(nonce) == 16 {
		want := chameleonHTTPToken(psk, nonce)
		got := req.Header.Get("X-Request-Id")
		ok = len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
	} else {
		ok = false
	}
	if !ok {
		resp := fmt.Sprintf("HTTP/1.1 404 Not Found\r\nServer: nginx\r\nContent-Type: text/html\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(nginx404HTML), nginx404HTML)
		_ = writeFull(pc, []byte(resp))
		return nil, errChameleonHTTP
	}
	okResp := "HTTP/1.1 200 OK\r\nServer: nginx\r\nContent-Type: application/octet-stream\r\nConnection: keep-alive\r\n\r\n"
	if err := writeFull(pc, []byte(okResp)); err != nil {
		return nil, err
	}
	_ = pc.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &chamBufConn{Conn: pc, br: br}, nil
	}
	return pc, nil
}

func dialChameleonCover(raw net.Conn, keys stealthKeys, tbl *sudokuTable, psk []byte, cover int) (*stealthConn, error) {
	switch cover {
	case chamCoverSudoku:
		sc := newSudokuConn(raw, tbl)
		return stealthClientHandshake(sc, keys, true)
	case chamCoverHTTP:
		if err := chameleonHTTPTokenOK(psk); err != nil {
			return nil, err
		}
		if err := chameleonHTTPClientPreface(raw, psk); err != nil {
			return nil, err
		}
		return stealthClientHandshake(raw, keys, false)
	default:
		return stealthClientHandshake(raw, keys, false)
	}
}

func chameleonHTTPTokenOK(psk []byte) error {
	if len(psk) == 0 {
		return errStealthEmptyPSK
	}
	return nil
}

type chameleonListener struct {
	ln       net.Listener
	psk      []byte
	keys     stealthKeys
	tbl      *sudokuTable
	sem      chan struct{}
	accepted chan net.Conn
	done     chan struct{}
	once     sync.Once
}

func newChameleonListener(ln net.Listener, psk []byte) (*chameleonListener, error) {
	keys, err := deriveStealthKeys(psk)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	cl := &chameleonListener{
		ln:       ln,
		psk:      append([]byte(nil), psk...),
		keys:     keys,
		tbl:      newSudokuTable(psk),
		sem:      make(chan struct{}, chamMaxPending),
		accepted: make(chan net.Conn, chamAcceptQueue),
		done:     make(chan struct{}),
	}
	go cl.acceptLoop()
	return cl, nil
}

func (l *chameleonListener) acceptLoop() {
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
			_ = c.SetDeadline(time.Now().Add(stealthHandshakeTimeout))
			var peek [chamSniffLen]byte
			n, err := io.ReadFull(c, peek[:])
			if err != nil {
				_ = c.Close()
				return
			}
			pc := &prefixConn{Conn: c, prefix: peek[:n]}

			var sc *stealthConn
			switch {
			case bytes.HasPrefix(peek[:n], []byte("POST ")) || bytes.HasPrefix(peek[:n], []byte("GET ")):
				hc, herr := chameleonHTTPServerPreface(pc, l.psk)
				if herr != nil {
					_ = pc.Close()
					return
				}
				sc, err = stealthServerHandshake(hc, l.keys, false)
			case l.allSudokuWire(peek[:n]):
				sc, err = stealthServerHandshake(newSudokuConn(pc, l.tbl), l.keys, true)
			default:
				sc, err = stealthServerHandshake(pc, l.keys, false)
			}
			if err != nil {
				_ = pc.Close()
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

func (l *chameleonListener) allSudokuWire(b []byte) bool {
	if len(b) < chamSniffLen {
		return false
	}
	for _, x := range b {
		if !l.tbl.isWireByte(x) {
			return false
		}
	}
	return true
}

func (l *chameleonListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.accepted:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chameleonListener) Close() error {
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

func (l *chameleonListener) Addr() net.Addr { return l.ln.Addr() }

// NewChameleonPoolClient dials a single-port polymorphic pool rotating across stealth, sudoku, and http-mask.
func NewChameleonPoolClient(peer string, conns int, psk []byte, opt StealthClientOptions) (*TCPPoolClient, error) {
	keys, err := deriveStealthKeys(psk)
	if err != nil {
		return nil, err
	}
	addrs, err := SplitPeers(peer)
	if err != nil {
		return nil, err
	}
	tbl := newSudokuTable(psk)
	pskCopy := append([]byte(nil), psk...)
	d := net.Dialer{Timeout: 5 * time.Second, LocalAddr: opt.LocalAddr}
	c, err := newSlotClient(opt.CC, addrs, conns, func(ctx context.Context, addr string) (net.Conn, error) {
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
		sc, err := dialChameleonCover(raw, keys, tbl, pskCopy, chameleonRandCover())
		if err != nil {
			_ = raw.Close()
			return nil, err
		}
		return sc, nil
	})
	if c != nil {
		c.SetRotate(chamRotateEvery, 0)
	}
	return c, err
}

// NewChameleonPoolServer listens on a single port accepting stealth, sudoku, and http-mask connections.
func NewChameleonPoolServer(addr string, psk []byte, cc *TCPCC) (*TCPPoolServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	cl, err := newChameleonListener(tunedListener{ln, cc}, psk)
	if err != nil {
		return nil, err
	}
	return newPoolServer(cl, cc), nil
}
