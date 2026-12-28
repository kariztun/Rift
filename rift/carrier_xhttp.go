package rift

import (
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"
)

// The xhttp carrier implements a clean-room MIT SplitHTTP transport over HTTP/2 + TLS:
// each pool slot multiplexes a downlink GET stream and an uplink POST stream carrying a
// random session ID, random x_padding query parameter, browser-like headers, and a
// PSK-derived HMAC token in X-Session-Token. Unauthenticated or malformed requests fall
// through cleanly to the decoy / nginx pages so active probes learn nothing.

const (
	xhttpTokenHdr      = "X-Session-Token"
	xhttpUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	xhttpPairTimeout   = 10 * time.Second
	xhttpSIDHexLen     = 32
	xhttpAlphaNumChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

func xhttpToken(psk []byte, sid string) string {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte("xhttp-v1:"))
	mac.Write([]byte(sid))
	var sum [sha256.Size]byte
	mac.Sum(sum[:0])
	return hex.EncodeToString(sum[:16])
}

func xhttpValidSID(sid string) bool {
	if len(sid) != xhttpSIDHexLen {
		return false
	}
	for i := 0; i < len(sid); i++ {
		c := sid[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func xhttpRandSID() string {
	var b [16]byte
	crand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func xhttpRandPad() string {
	var b [65]byte
	crand.Read(b[:])
	n := 32 + int(b[0])%33 // 32..64 chars
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = xhttpAlphaNumChars[int(b[1+i])%len(xhttpAlphaNumChars)]
	}
	return string(out)
}

func newXHTTPTransport(eng *tlsEngine, o HTTPClientOptions, tcpConn *atomic.Pointer[net.Conn]) (http.RoundTripper, func()) {
	if eng != nil && eng.useUTLS() {
		tr := &http2.Transport{
			MaxReadFrameSize: 128 << 10,
			DialTLSContext: func(ctx context.Context, _, a string, _ *tls.Config) (net.Conn, error) {
				c, err := eng.dial(ctx, a)
				if err == nil {
					tunePoolSocket(c, o.TLS.CC)
					tcpConn.Store(&c)
				}
				return c, err
			},
		}
		return tr, func() {
			tr.CloseIdleConnections()
			if cp := tcpConn.Load(); cp != nil {
				(*cp).Close()
			}
		}
	}
	var protos http.Protocols
	protos.SetHTTP2(o.Secure)
	protos.SetUnencryptedHTTP2(!o.Secure)
	dialer := &net.Dialer{Timeout: 5 * time.Second, LocalAddr: o.TLS.LocalAddr}
	tr := &http.Transport{
		Protocols:           &protos,
		DisableKeepAlives:   false,
		MaxIdleConnsPerHost: 1,
		ForceAttemptHTTP2:   true,
		HTTP2: &http.HTTP2Config{
			MaxReadFrameSize:              128 << 10,
			MaxReceiveBufferPerStream:     2 << 20,
			MaxReceiveBufferPerConnection: 4 << 20,
		},
		DialContext: func(ctx context.Context, _, a string) (net.Conn, error) {
			c, err := dialer.DialContext(ctx, "tcp", a)
			if err != nil {
				return nil, err
			}
			tunePoolSocket(c, o.TLS.CC)
			if o.DialHook != nil {
				c, err = o.DialHook(c)
			}
			if err == nil {
				tcpConn.Store(&c)
			}
			return c, err
		},
	}
	if eng != nil {
		tr.DialTLSContext = func(ctx context.Context, _, a string) (net.Conn, error) {
			c, err := eng.dial(ctx, a)
			if err == nil {
				tunePoolSocket(c, o.TLS.CC)
				tcpConn.Store(&c)
			}
			return c, err
		}
	}
	return tr, func() {
		tr.CloseIdleConnections()
		if cp := tcpConn.Load(); cp != nil {
			(*cp).Close()
		}
	}
}

// NewXHTTPPoolClient dials a SplitHTTP/XHTTP pool over HTTP/2 + TLS (GET downlink + POST uplink).
func NewXHTTPPoolClient(peer string, conns int, psk []byte, o HTTPClientOptions) (*TCPPoolClient, error) {
	if len(psk) == 0 {
		return nil, errStealthEmptyPSK
	}
	addrs, err := SplitPeers(peer)
	if err != nil {
		return nil, err
	}
	path := strings.TrimRight(normPath(o.Path), "/")
	scheme := "http"
	var eng *tlsEngine
	if o.Secure {
		scheme = "https"
		if eng, err = o.engine("h2"); err != nil {
			return nil, err
		}
	}
	c, err := newSlotClient(o.TLS.CC, addrs, conns, func(ctx context.Context, addr string) (net.Conn, error) {
		var tcpConn atomic.Pointer[net.Conn]
		rt, closeTr := newXHTTPTransport(eng, o, &tcpConn)
		sid := xhttpRandSID()
		tok := xhttpToken(psk, sid)
		host := o.host(addr)
		baseURL := scheme + "://" + addr + path + "/" + sid
		reqPath := path + "/" + sid

		gctx, cancelGet := context.WithCancel(ctx)
		pctx, cancelPost := context.WithCancel(ctx)

		getReq, err := http.NewRequestWithContext(gctx, "GET", baseURL+"?x_padding="+xhttpRandPad(), nil)
		if err != nil {
			cancelGet()
			cancelPost()
			closeTr()
			return nil, err
		}
		getReq.Host = host
		getReq.Header.Set("User-Agent", xhttpUserAgent)
		getReq.Header.Set("Accept", "text/event-stream")
		getReq.Header.Set("Cache-Control", "no-cache")
		getReq.Header.Set(xhttpTokenHdr, tok)
		for k, v := range o.Headers {
			getReq.Header.Set(k, v)
		}
		if o.ProbeGuard != nil {
			getReq.Header.Set(probeGuardHdr, probeGuardToken(o.ProbeGuard, "GET", reqPath, time.Now()))
		}

		pr, pw := io.Pipe()
		postReq, err := http.NewRequestWithContext(pctx, "POST", baseURL+"?x_padding="+xhttpRandPad(), pr)
		if err != nil {
			cancelGet()
			cancelPost()
			pw.Close()
			closeTr()
			return nil, err
		}
		postReq.Host = host
		postReq.ContentLength = -1
		postReq.Header.Set("User-Agent", xhttpUserAgent)
		postReq.Header.Set("Content-Type", "application/octet-stream")
		postReq.Header.Set("Cache-Control", "no-cache")
		postReq.Header.Set(xhttpTokenHdr, tok)
		for k, v := range o.Headers {
			postReq.Header.Set(k, v)
		}
		if o.ProbeGuard != nil {
			postReq.Header.Set(probeGuardHdr, probeGuardToken(o.ProbeGuard, "POST", reqPath, time.Now()))
		}

		httpCli := &http.Client{Transport: rt}
		t := time.AfterFunc(10*time.Second, func() {
			cancelGet()
			cancelPost()
		})
		getResp, err := httpCli.Do(getReq)
		if !t.Stop() && err == nil {
			err = context.DeadlineExceeded
		}
		if err == nil && getResp.StatusCode != http.StatusOK {
			getResp.Body.Close()
			err = errors.New("xhttp: server answered " + getResp.Status)
		}
		if err != nil {
			cancelGet()
			cancelPost()
			pw.Close()
			closeTr()
			return nil, err
		}

		var closeOnce sync.Once
		var connRef atomic.Pointer[h2Conn]
		doClose := func() {
			closeOnce.Do(func() {
				pw.CloseWithError(io.EOF)
				cancelPost()
				cancelGet()
				getResp.Body.Close()
				closeTr()
			})
		}

		conn := newH2Conn(getResp.Body, pw, nil, doClose, h2Addr{"client"}, h2Addr{addr})
		conn.netConn = func() net.Conn {
			if cp := tcpConn.Load(); cp != nil {
				return *cp
			}
			return nil
		}
		connRef.Store(conn)

		go func() {
			resp, _ := httpCli.Do(postReq)
			if resp != nil && resp.Body != nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
			if hc := connRef.Load(); hc != nil {
				hc.Close()
			}
		}()

		return conn, nil
	})
	if c != nil {
		c.noDirect = true
		if eng != nil {
			c.tlsFn = eng.info
		}
	}
	return c, err
}

type xhttpSess struct {
	mu         sync.Mutex
	sid        string
	getClaimed bool
	getW       http.ResponseWriter
	getFl      http.Flusher
	postBody   io.ReadCloser
	ready      chan struct{} // closed once both GET and POST arrived or session closed
	done       chan struct{} // closed when session finishes or times out
	started    bool
	closed     bool
	conn       *h2Conn
	timer      *time.Timer
	onDrop     func(string)
	closeOne   sync.Once
	pairOne    sync.Once
}

func (s *xhttpSess) close() {
	s.closeOne.Do(func() {
		s.mu.Lock()
		s.closed = true
		if s.timer != nil {
			s.timer.Stop()
		}
		c := s.conn
		s.mu.Unlock()
		s.pairOne.Do(func() { close(s.ready) })
		close(s.done)
		if c != nil {
			c.Close()
		}
		if s.onDrop != nil {
			s.onDrop(s.sid)
		}
	})
}

func serveDecoyOrNginx(w http.ResponseWriter, r *http.Request, decoy http.Handler) {
	if decoy != nil {
		decoy.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Server", "nginx")
	w.Header().Set("Content-Type", "text/html")
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, nginxWelcomeHTML)
		return
	}
	w.WriteHeader(http.StatusNotFound)
	io.WriteString(w, nginx404HTML)
}

// NewXHTTPPoolServer listens on addr for SplitHTTP/XHTTP pool connections.
func NewXHTTPPoolServer(addr string, psk []byte, o HTTPServerOptions) (*TCPPoolServer, error) {
	if len(psk) == 0 {
		return nil, errStealthEmptyPSK
	}
	base := strings.TrimRight(normPath(o.Path), "/")
	prefix := base + "/"
	return newHTTPPoolServer(addr, o, func(l *httpListener) http.Handler {
		var mu sync.Mutex
		sessions := map[string]*xhttpSess{}

		dropSess := func(sid string) {
			mu.Lock()
			delete(sessions, sid)
			mu.Unlock()
		}

		getOrCreate := func(sid string) *xhttpSess {
			mu.Lock()
			defer mu.Unlock()
			if s, ok := sessions[sid]; ok {
				return s
			}
			s := &xhttpSess{
				sid:    sid,
				ready:  make(chan struct{}),
				done:   make(chan struct{}),
				onDrop: dropSess,
			}
			s.timer = time.AfterFunc(xhttpPairTimeout, s.close)
			sessions[sid] = s
			return s
		}

		tryPair := func(s *xhttpSess, remote string) {
			s.mu.Lock()
			if s.closed || s.started || s.getW == nil || s.postBody == nil {
				s.mu.Unlock()
				return
			}
			s.started = true
			if s.timer != nil {
				s.timer.Stop()
			}
			w, fl, body := s.getW, s.getFl, s.postBody
			ra, _ := net.ResolveTCPAddr("tcp", remote)
			var rem net.Addr = h2Addr{remote}
			if ra != nil {
				rem = ra
			}
			conn := newH2Conn(body, w, fl.Flush, s.close, l.addr, rem)
			s.conn = conn
			s.mu.Unlock()
			s.pairOne.Do(func() { close(s.ready) })
			l.push(conn)
		}

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.Method != http.MethodGet && r.Method != http.MethodPost) || !strings.HasPrefix(r.URL.Path, prefix) {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			sid := strings.TrimPrefix(r.URL.Path, prefix)
			if !xhttpValidSID(sid) {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			wantTok := xhttpToken(psk, sid)
			gotTok := r.Header.Get(xhttpTokenHdr)
			if len(gotTok) != len(wantTok) || subtle.ConstantTimeCompare([]byte(gotTok), []byte(wantTok)) != 1 {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			if o.ProbeGuard != nil && !probeGuardOK(o.ProbeGuard, r, time.Now()) {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}

			sess := getOrCreate(sid)
			if r.Method == http.MethodGet {
				fl, ok := w.(http.Flusher)
				if !ok {
					sess.close()
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				sess.mu.Lock()
				if sess.closed || sess.getClaimed {
					sess.mu.Unlock()
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				sess.getClaimed = true
				sess.mu.Unlock()

				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(http.StatusOK)
				fl.Flush()

				sess.mu.Lock()
				if sess.closed {
					sess.mu.Unlock()
					return
				}
				sess.getW = w
				sess.getFl = fl
				sess.mu.Unlock()

				tryPair(sess, r.RemoteAddr)
				select {
				case <-sess.ready:
				case <-sess.done:
				case <-l.done:
					sess.close()
				case <-r.Context().Done():
					sess.close()
				}
				sess.mu.Lock()
				c := sess.conn
				sess.mu.Unlock()
				if c != nil {
					c.wait(r.Context())
					sess.close()
					return
				}
				sess.close()
				return
			}

			// POST uplink handler
			sess.mu.Lock()
			if sess.closed || sess.postBody != nil {
				sess.mu.Unlock()
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			sess.postBody = r.Body
			sess.mu.Unlock()

			tryPair(sess, r.RemoteAddr)
			select {
			case <-sess.ready:
			case <-sess.done:
			case <-l.done:
				sess.close()
			case <-r.Context().Done():
				sess.close()
			}
			sess.mu.Lock()
			c := sess.conn
			sess.mu.Unlock()
			if c == nil {
				sess.close()
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			select {
			case <-c.done:
			case <-l.done:
				c.Close()
			case <-r.Context().Done():
				c.Close()
			}
			w.WriteHeader(http.StatusOK)
		})
	})
}
