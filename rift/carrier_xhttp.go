package rift

import (
	"bytes"
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kariztun/rift/internal/xtls/xhttp"
	"golang.org/x/net/http2"
)

// The xhttp carrier runs Rift's pool over an extracted, customized Xray-core
// v26.12.22 SplitHTTP/XHTTP transport (internal/xtls/xhttp, MPL-2.0):
//   - Modes: packet-up (default: discrete chunked POST /<path>/<sid>/<seq> with
//     batched coalescing & out-of-order seq reordering), stream-up (streaming
//     POST /<path>/<sid>), and stream-one (single full-duplex POST /<path>).
//   - XMUX: rotating pool of HTTP/2 + uTLS transports per peer with request/age
//     caps and graceful drain of retired connections.
//   - X-Padding: tokenish base62 Huffman-calibrated padding in Referer query on
//     requests and X-Padding header on authenticated responses. Unauthenticated
//     or malformed padding requests fall through silently to decoy/nginx pages
//     with zero tunnel headers leaked.

const (
	xhttpTokenHdr      = "X-Session-Token"
	xhttpStreamOneKey  = "stream-one"
	xhttpUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	xhttpPairTimeout   = 15 * time.Second
	xhttpSIDHexLen     = 32
	xhttpMaxPostBytes  = 512 << 10 // client coalesced chunk cap per packet-up POST
	xhttpSrvMaxPost    = 1 << 20   // server per-POST body cap
	xhttpPipeCap       = 2 << 20   // client upload coalescing buffer cap
	xhttpMaxInFlight   = 4         // concurrent pipelined packet-up POSTs per slot
	xhttpMaxBufPackets = 64        // server out-of-order reorder buffer depth
)

// NormXHTTPMode normalizes an XHTTP mode string. Empty and "auto" map to
// "packet-up" on the client (and accept all three modes on the server).
func NormXHTTPMode(m string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "", "auto":
		return "auto", nil
	case "packet-up", "stream-up", "stream-one":
		return strings.ToLower(strings.TrimSpace(m)), nil
	default:
		return "", fmt.Errorf("xhttp-mode must be auto|packet-up|stream-up|stream-one, got %q", m)
	}
}

func xhttpClientMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "stream-up":
		return "stream-up"
	case "stream-one":
		return "stream-one"
	default:
		return "packet-up"
	}
}

func xhttpServerModeAllowed(cfgMode, reqMode string) bool {
	m := strings.ToLower(strings.TrimSpace(cfgMode))
	return m == "" || m == "auto" || m == reqMode
}

func xhttpToken(psk []byte, sid string) string {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte("xhttp-v1:"))
	mac.Write([]byte(sid))
	var sum [sha256.Size]byte
	mac.Sum(sum[:0])
	return hex.EncodeToString(sum[:16])
}

func xhttpTokenOK(psk []byte, sid, got string) bool {
	want := xhttpToken(psk, sid)
	return len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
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

func xhttpApplyReqPadding(req *http.Request, scheme, host, basePath string, padRange xhttp.RangeConfig) {
	refBase := scheme + "://" + host + basePath
	xhttp.ApplyToRequest(req, xhttp.PlacementConfig{
		Placement: xhttp.PlacementQueryInHeader,
		Header:    "Referer",
		Key:       xhttp.DefaultPaddingKey,
		RawURL:    refBase,
	}, xhttp.PaddingMethodTokenish, int(padRange.Rand()))
}

type xhttpTransport struct {
	rt      http.RoundTripper
	httpCli *http.Client
	tcpConn atomic.Pointer[net.Conn]
	closeFn func()
	closed  atomic.Bool
}

func (t *xhttpTransport) IsClosed() bool { return t.closed.Load() }

func (t *xhttpTransport) Close() error {
	if t.closed.CompareAndSwap(false, true) && t.closeFn != nil {
		t.closeFn()
	}
	return nil
}

func (t *xhttpTransport) netConn() net.Conn {
	if cp := t.tcpConn.Load(); cp != nil {
		return *cp
	}
	return nil
}

func newXHTTPTransport(eng *tlsEngine, o HTTPClientOptions) *xhttpTransport {
	xt := &xhttpTransport{}
	if eng != nil && eng.useUTLS() {
		tr := &http2.Transport{
			MaxReadFrameSize: 128 << 10,
			DialTLSContext: func(ctx context.Context, _, a string, _ *tls.Config) (net.Conn, error) {
				c, err := eng.dial(ctx, a)
				if err == nil {
					tunePoolSocket(c, o.TLS.CC)
					xt.tcpConn.Store(&c)
				}
				return c, err
			},
		}
		xt.rt = tr
		xt.httpCli = &http.Client{Transport: tr}
		xt.closeFn = func() {
			tr.CloseIdleConnections()
			if cp := xt.tcpConn.Load(); cp != nil {
				(*cp).Close()
			}
		}
		return xt
	}
	var protos http.Protocols
	protos.SetHTTP2(o.Secure)
	protos.SetUnencryptedHTTP2(!o.Secure)
	dialer := &net.Dialer{Timeout: 5 * time.Second, LocalAddr: o.TLS.LocalAddr}
	tr := &http.Transport{
		Protocols:           &protos,
		DisableKeepAlives:   false,
		MaxIdleConnsPerHost: 2,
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
				xt.tcpConn.Store(&c)
			}
			return c, err
		},
	}
	if eng != nil {
		tr.DialTLSContext = func(ctx context.Context, _, a string) (net.Conn, error) {
			c, err := eng.dial(ctx, a)
			if err == nil {
				tunePoolSocket(c, o.TLS.CC)
				xt.tcpConn.Store(&c)
			}
			return c, err
		}
	}
	xt.rt = tr
	xt.httpCli = &http.Client{Transport: tr}
	xt.closeFn = func() {
		tr.CloseIdleConnections()
		if cp := xt.tcpConn.Load(); cp != nil {
			(*cp).Close()
		}
	}
	return xt
}

// NewXHTTPPoolClient dials an Xray-style SplitHTTP/XHTTP pool over HTTP/2 + TLS
// with XMUX transport rotation and tokenish X-Padding. Mode defaults to packet-up.
func NewXHTTPPoolClient(peer string, conns int, psk []byte, o HTTPClientOptions) (*TCPPoolClient, error) {
	if len(psk) == 0 {
		return nil, errStealthEmptyPSK
	}
	addrs, err := SplitPeers(peer)
	if err != nil {
		return nil, err
	}
	mode := xhttpClientMode(o.XHTTPMode)
	padRange := xhttp.ParseRange(o.XHTTPPadding, xhttp.DefaultPaddingRange)
	xmuxCfg := xhttp.DefaultXmuxConfig()
	if o.XHTTPXmux != nil {
		xmuxCfg = *o.XHTTPXmux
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

	var mgrMu sync.Mutex
	mgrs := make(map[string]*xhttp.XmuxManager, len(addrs))
	getMgr := func(addr string) *xhttp.XmuxManager {
		mgrMu.Lock()
		defer mgrMu.Unlock()
		if m, ok := mgrs[addr]; ok {
			return m
		}
		m := xhttp.NewXmuxManager(xmuxCfg, func() xhttp.XmuxConn {
			return newXHTTPTransport(eng, o)
		})
		mgrs[addr] = m
		return m
	}

	postChunk := func(ctx context.Context, mgr *xhttp.XmuxManager, addr, host, sid, seqStr string, chunk []byte) error {
		reqPath := path + "/" + sid + "/" + seqStr
		urlStr := scheme + "://" + addr + reqPath
		tok := xhttpToken(psk, sid)
		for attempt := range 2 {
			xc := mgr.Acquire()
			if xc == nil {
				return net.ErrClosed
			}
			xc.LeftRequests.Add(-1)
			xt := xc.Conn.(*xhttpTransport)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(chunk))
			if err != nil {
				mgr.Release(xc)
				return err
			}
			req.Host = host
			req.ContentLength = int64(len(chunk))
			req.Header.Set("User-Agent", xhttpUserAgent)
			req.Header.Set("Content-Type", "application/octet-stream")
			req.Header.Set("Cache-Control", "no-cache")
			req.Header.Set(xhttpTokenHdr, tok)
			for k, v := range o.Headers {
				req.Header.Set(k, v)
			}
			xhttpApplyReqPadding(req, scheme, host, path, padRange)
			if o.ProbeGuard != nil {
				req.Header.Set(probeGuardHdr, probeGuardToken(o.ProbeGuard, http.MethodPost, reqPath, time.Now()))
			}
			resp, err := xt.httpCli.Do(req)
			if err != nil {
				mgr.Retire(xc)
				mgr.Release(xc)
				if attempt == 0 && ctx.Err() == nil {
					continue
				}
				return err
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			mgr.Release(xc)
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("xhttp packet-up: server answered %s", resp.Status)
			}
			return nil
		}
		return net.ErrClosed
	}

	c, err := newSlotClient(o.TLS.CC, addrs, conns, func(ctx context.Context, addr string) (net.Conn, error) {
		mgr := getMgr(addr)
		host := o.host(addr)

		if mode == "stream-one" {
			xc := mgr.Acquire()
			if xc == nil {
				return nil, net.ErrClosed
			}
			xc.LeftRequests.Add(-1)
			xt := xc.Conn.(*xhttpTransport)
			pctx, cancelPost := context.WithCancel(ctx)
			pr, pw := io.Pipe()
			reqPath := path
			req, err := http.NewRequestWithContext(pctx, http.MethodPost, scheme+"://"+addr+reqPath, pr)
			if err != nil {
				cancelPost()
				_ = pw.Close()
				mgr.Release(xc)
				return nil, err
			}
			req.Host = host
			req.ContentLength = -1
			req.Header.Set("User-Agent", xhttpUserAgent)
			req.Header.Set("Content-Type", "application/octet-stream")
			req.Header.Set("Cache-Control", "no-cache")
			req.Header.Set(xhttpTokenHdr, xhttpToken(psk, xhttpStreamOneKey))
			for k, v := range o.Headers {
				req.Header.Set(k, v)
			}
			xhttpApplyReqPadding(req, scheme, host, path, padRange)
			if o.ProbeGuard != nil {
				req.Header.Set(probeGuardHdr, probeGuardToken(o.ProbeGuard, http.MethodPost, reqPath, time.Now()))
			}
			t := time.AfterFunc(10*time.Second, cancelPost)
			resp, err := xt.httpCli.Do(req)
			if !t.Stop() && err == nil {
				err = context.DeadlineExceeded
			}
			if err == nil && resp.StatusCode != http.StatusOK {
				_ = resp.Body.Close()
				err = errors.New("xhttp stream-one: server answered " + resp.Status)
			}
			if err != nil {
				cancelPost()
				_ = pw.Close()
				mgr.Retire(xc)
				mgr.Release(xc)
				return nil, err
			}
			var closeOnce sync.Once
			doClose := func() {
				closeOnce.Do(func() {
					_ = pw.CloseWithError(io.EOF)
					cancelPost()
					_ = resp.Body.Close()
					mgr.Release(xc)
				})
			}
			conn := newH2Conn(resp.Body, pw, nil, doClose, h2Addr{"client"}, h2Addr{addr})
			conn.netConn = xt.netConn
			return conn, nil
		}

		// packet-up and stream-up both open a long-lived GET downlink first.
		getXC := mgr.Acquire()
		if getXC == nil {
			return nil, net.ErrClosed
		}
		getXC.LeftRequests.Add(-1)
		getXT := getXC.Conn.(*xhttpTransport)

		sid := xhttpRandSID()
		tok := xhttpToken(psk, sid)
		reqPath := path + "/" + sid
		baseURL := scheme + "://" + addr + reqPath

		gctx, cancelGet := context.WithCancel(ctx)
		getReq, err := http.NewRequestWithContext(gctx, http.MethodGet, baseURL, nil)
		if err != nil {
			cancelGet()
			mgr.Release(getXC)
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
		xhttpApplyReqPadding(getReq, scheme, host, path, padRange)
		if o.ProbeGuard != nil {
			getReq.Header.Set(probeGuardHdr, probeGuardToken(o.ProbeGuard, http.MethodGet, reqPath, time.Now()))
		}
		t := time.AfterFunc(10*time.Second, cancelGet)
		getResp, err := getXT.httpCli.Do(getReq)
		if !t.Stop() && err == nil {
			err = context.DeadlineExceeded
		}
		if err == nil && getResp.StatusCode != http.StatusOK {
			_ = getResp.Body.Close()
			err = errors.New("xhttp: server answered " + getResp.Status)
		}
		if err != nil {
			cancelGet()
			mgr.Retire(getXC)
			mgr.Release(getXC)
			return nil, err
		}

		if mode == "stream-up" {
			postXC := mgr.Acquire()
			if postXC == nil {
				cancelGet()
				_ = getResp.Body.Close()
				mgr.Release(getXC)
				return nil, net.ErrClosed
			}
			postXC.LeftRequests.Add(-1)
			postXT := postXC.Conn.(*xhttpTransport)
			pctx, cancelPost := context.WithCancel(ctx)
			pr, pw := io.Pipe()
			postReq, err := http.NewRequestWithContext(pctx, http.MethodPost, baseURL, pr)
			if err != nil {
				cancelGet()
				cancelPost()
				_ = pw.Close()
				_ = getResp.Body.Close()
				mgr.Release(getXC)
				mgr.Release(postXC)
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
			xhttpApplyReqPadding(postReq, scheme, host, path, padRange)
			if o.ProbeGuard != nil {
				postReq.Header.Set(probeGuardHdr, probeGuardToken(o.ProbeGuard, http.MethodPost, reqPath, time.Now()))
			}
			var closeOnce sync.Once
			var connRef atomic.Pointer[h2Conn]
			doClose := func() {
				closeOnce.Do(func() {
					_ = pw.CloseWithError(io.EOF)
					cancelPost()
					cancelGet()
					_ = getResp.Body.Close()
					mgr.Release(getXC)
				})
			}
			conn := newH2Conn(getResp.Body, pw, nil, doClose, h2Addr{"client"}, h2Addr{addr})
			conn.netConn = getXT.netConn
			connRef.Store(conn)
			go func() {
				resp, perr := postXT.httpCli.Do(postReq)
				if perr != nil {
					mgr.Retire(postXC)
				}
				if resp != nil && resp.Body != nil {
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
				}
				mgr.Release(postXC)
				if hc := connRef.Load(); hc != nil {
					hc.Close()
				}
			}()
			return conn, nil
		}

		// Default: packet-up mode with coalescing PacketPipe + bounded pipelined POSTs.
		pipe := xhttp.NewPacketPipe(xhttpPipeCap)
		uctx, cancelUp := context.WithCancel(ctx)
		var closeOnce sync.Once
		var connRef atomic.Pointer[h2Conn]
		doClose := func() {
			closeOnce.Do(func() {
				pipe.CloseWithError(net.ErrClosed)
				cancelUp()
				cancelGet()
				_ = getResp.Body.Close()
				mgr.Release(getXC)
			})
		}
		conn := newH2Conn(getResp.Body, pipe, nil, doClose, h2Addr{"client"}, h2Addr{addr})
		conn.netConn = getXT.netConn
		connRef.Store(conn)

		go func() {
			sem := make(chan struct{}, xhttpMaxInFlight)
			var seq uint64
			for {
				chunk, rerr := pipe.ReadChunk(xhttpMaxPostBytes)
				if rerr != nil {
					if !errors.Is(rerr, io.EOF) {
						if hc := connRef.Load(); hc != nil {
							hc.Close()
						}
					}
					return
				}
				seqStr := strconv.FormatUint(seq, 10)
				seq++
				select {
				case sem <- struct{}{}:
				case <-uctx.Done():
					return
				}
				go func(seqStr string, chunk []byte) {
					defer func() { <-sem }()
					if err := postChunk(uctx, mgr, addr, host, sid, seqStr, chunk); err != nil {
						if hc := connRef.Load(); hc != nil {
							hc.Close()
						}
					}
				}(seqStr, chunk)
			}
		}()

		return conn, nil
	})
	if c != nil {
		c.noDirect = true
		c.onClose = func() {
			mgrMu.Lock()
			list := make([]*xhttp.XmuxManager, 0, len(mgrs))
			for _, m := range mgrs {
				list = append(list, m)
			}
			mgrs = map[string]*xhttp.XmuxManager{}
			mgrMu.Unlock()
			for _, m := range list {
				m.CloseAll()
			}
		}
		if eng != nil {
			c.tlsFn = eng.info
		}
	}
	return c, err
}

type xhttpSess struct {
	mu          sync.Mutex
	sid         string
	getClaimed  bool
	uploadQueue *xhttp.UploadQueue
	closed      bool
	conn        *h2Conn
	timer       *time.Timer
	onDrop      func(string)
	closeOne    sync.Once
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
		_ = s.uploadQueue.Close()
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

func xhttpRemoteAddr(remote string) net.Addr {
	if ra, err := net.ResolveTCPAddr("tcp", remote); err == nil && ra != nil {
		return ra
	}
	return h2Addr{remote}
}

// NewXHTTPPoolServer listens on addr for Xray-style SplitHTTP/XHTTP connections
// (supporting packet-up, stream-up, and stream-one simultaneously in auto mode).
func NewXHTTPPoolServer(addr string, psk []byte, o HTTPServerOptions) (*TCPPoolServer, error) {
	if len(psk) == 0 {
		return nil, errStealthEmptyPSK
	}
	base := strings.TrimRight(normPath(o.Path), "/")
	prefix := base + "/"
	padRange := xhttp.ParseRange(o.XHTTPPadding, xhttp.DefaultPaddingRange)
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
				sid:         sid,
				uploadQueue: xhttp.NewUploadQueue(xhttpMaxBufPackets),
				onDrop:      dropSess,
			}
			s.timer = time.AfterFunc(xhttpPairTimeout, s.close)
			sessions[sid] = s
			return s
		}

		checkPadding := func(r *http.Request) bool {
			val, _ := xhttp.ExtractFromRequest(r)
			return xhttp.IsPaddingValid(val, padRange, "")
		}

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// stream-one: POST <base>
			if r.URL.Path == base && r.Method == http.MethodPost {
				if !xhttpServerModeAllowed(o.XHTTPMode, "stream-one") ||
					!xhttpTokenOK(psk, xhttpStreamOneKey, r.Header.Get(xhttpTokenHdr)) ||
					!checkPadding(r) ||
					(o.ProbeGuard != nil && !probeGuardOK(o.ProbeGuard, r, time.Now())) {
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				fl, ok := w.(http.Flusher)
				if !ok {
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				xhttp.ApplyToResponse(w, padRange, xhttp.PaddingMethodTokenish)
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(http.StatusOK)
				fl.Flush()
				conn := newH2Conn(r.Body, w, fl.Flush, nil, l.addr, xhttpRemoteAddr(r.RemoteAddr))
				l.push(conn)
				conn.wait(r.Context())
				return
			}

			if (r.Method != http.MethodGet && r.Method != http.MethodPost) || !strings.HasPrefix(r.URL.Path, prefix) {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			rest := strings.TrimPrefix(r.URL.Path, prefix)
			sid, seqStr, hasSeq := strings.Cut(rest, "/")
			if !xhttpValidSID(sid) || (hasSeq && (seqStr == "" || strings.Contains(seqStr, "/"))) {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			if !xhttpTokenOK(psk, sid, r.Header.Get(xhttpTokenHdr)) ||
				!checkPadding(r) ||
				(o.ProbeGuard != nil && !probeGuardOK(o.ProbeGuard, r, time.Now())) {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}

			// packet-up chunk: POST /<path>/<sid>/<seq>
			if hasSeq {
				if r.Method != http.MethodPost || !xhttpServerModeAllowed(o.XHTTPMode, "packet-up") {
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				seq, err := strconv.ParseUint(seqStr, 10, 64)
				if err != nil {
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				if r.ContentLength > xhttpSrvMaxPost {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					return
				}
				payload, err := io.ReadAll(io.LimitReader(r.Body, xhttpSrvMaxPost+1))
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if len(payload) > xhttpSrvMaxPost {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					return
				}
				sess := getOrCreate(sid)
				if err := sess.uploadQueue.Push(xhttp.Packet{Payload: payload, Seq: seq}); err != nil {
					w.WriteHeader(http.StatusConflict)
					return
				}
				xhttp.ApplyToResponse(w, padRange, xhttp.PaddingMethodTokenish)
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusOK)
				return
			}

			// GET downlink (shared by packet-up and stream-up)
			if r.Method == http.MethodGet {
				fl, ok := w.(http.Flusher)
				if !ok {
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				sess := getOrCreate(sid)
				sess.mu.Lock()
				if sess.closed || sess.getClaimed {
					sess.mu.Unlock()
					serveDecoyOrNginx(w, r, l.decoy)
					return
				}
				sess.getClaimed = true
				if sess.timer != nil {
					sess.timer.Stop()
				}
				sess.mu.Unlock()

				xhttp.ApplyToResponse(w, padRange, xhttp.PaddingMethodTokenish)
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(http.StatusOK)
				fl.Flush()

				conn := newH2Conn(sess.uploadQueue, w, fl.Flush, sess.close, l.addr, xhttpRemoteAddr(r.RemoteAddr))
				sess.mu.Lock()
				if sess.closed {
					sess.mu.Unlock()
					return
				}
				sess.conn = conn
				sess.mu.Unlock()

				l.push(conn)
				conn.wait(r.Context())
				sess.close()
				return
			}

			// stream-up uplink: POST /<path>/<sid>
			if !xhttpServerModeAllowed(o.XHTTPMode, "stream-up") {
				serveDecoyOrNginx(w, r, l.decoy)
				return
			}
			sess := getOrCreate(sid)
			if err := sess.uploadQueue.Push(xhttp.Packet{Reader: r.Body}); err != nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			xhttp.ApplyToResponse(w, padRange, xhttp.PaddingMethodTokenish)
			w.Header().Set("X-Accel-Buffering", "no")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			sess.mu.Lock()
			c := sess.conn
			sess.mu.Unlock()
			if c != nil {
				select {
				case <-c.done:
				case <-l.done:
					c.Close()
				case <-r.Context().Done():
					c.Close()
				}
			} else {
				select {
				case <-l.done:
					sess.close()
				case <-r.Context().Done():
					sess.close()
				}
			}
		})
	})
}
