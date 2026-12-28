package main

// Built-in GitHub release update relay through the live tunnel (5.1.2).
//
// Multiplexes on the reserved target port 0 (speedTestPort) using op byte 'R' (distinct from 'D'/'U' speed tests):
//
//	Client -> Server: [2B port=0][1B 'R'][1B flags][2B urlLen][urlBytes]
//	  flags: 0 = GET body, 1 = HEAD/redirect probe (GET with CheckRedirect=ErrUseLastResponse)
//	Server -> Client: [2B status][2B metaLen][metaBytes][bodyBytes when flags==0 && status==200]
//	  status==0 indicates a relay error described in metaBytes.
//
// Old servers (< 5.1.2) read 9 bytes in serveSpeedTest, see an unknown op byte, and reset the stream immediately,
// so mixed-version pairs degrade cleanly without hanging or breaking speed tests. Only strict HTTPS GitHub release
// URLs (and GitHub release redirect hosts) are allowed, so the relay cannot be turned into a general proxy.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kariztun/rift/rift"
)

const (
	updateRelayOp          = byte('R')
	updateRelayFlagGet     = byte(0)
	updateRelayFlagHead    = byte(1)
	updateRelayMaxURL      = 512
	updateRelayMaxMeta     = 1024
	updateRelayMaxBytes    = 64 << 20
	updateRelayGetTimeout  = 3 * time.Minute
	updateRelayHeadTimeout = 15 * time.Second
)

var (
	updateRelaySem = make(chan struct{}, 4)

	updateRelayGitHubPathRe = regexp.MustCompile(`^/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/releases/(latest|latest/download/[A-Za-z0-9_.-]+|download/[A-Za-z0-9_.+-]+/[A-Za-z0-9_.-]+)$`)
	updateRelayRawPathRe    = regexp.MustCompile(`^/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/(main|master|refs/tags/[A-Za-z0-9_.+-]+)/install\.sh$`)

	updateRelayRedirectHosts = map[string]bool{
		"github.com":                           true,
		"objects.githubusercontent.com":        true,
		"release-assets.githubusercontent.com": true,
		"codeload.github.com":                  true,
		"raw.githubusercontent.com":            true,
	}

	// Test seams (nil in production).
	updateRelayAllowTestURL func(*url.URL) bool
	updateRelayHTTPClient   func(headOnly bool) *http.Client
)

func validateUpdateRelayURL(raw string) (*url.URL, error) {
	if raw == "" || len(raw) > updateRelayMaxURL {
		return nil, errors.New("update relay: invalid URL length")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return nil, errors.New("update relay: URL contains control or whitespace characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("update relay: bad URL: %w", err)
	}
	if updateRelayAllowTestURL != nil && updateRelayAllowTestURL(u) {
		return u, nil
	}
	if !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return nil, errors.New("update relay: URL not in GitHub release allowlist")
	}
	if p := u.Port(); p != "" && p != "443" {
		return nil, errors.New("update relay: URL not in GitHub release allowlist")
	}
	if strings.Contains(u.Path, "..") || strings.Contains(u.RawPath, "..") {
		return nil, errors.New("update relay: URL not in GitHub release allowlist")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "github.com":
		if !updateRelayGitHubPathRe.MatchString(u.Path) {
			return nil, errors.New("update relay: URL not in GitHub release allowlist")
		}
	case "raw.githubusercontent.com":
		if !updateRelayRawPathRe.MatchString(u.Path) {
			return nil, errors.New("update relay: URL not in GitHub release allowlist")
		}
	default:
		return nil, errors.New("update relay: URL not in GitHub release allowlist")
	}
	return u, nil
}

func validateUpdateRelayRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 6 {
		return errors.New("update relay: too many redirects")
	}
	u := req.URL
	if updateRelayAllowTestURL != nil && updateRelayAllowTestURL(u) {
		return nil
	}
	if !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return errors.New("update relay: redirect blocked")
	}
	if p := u.Port(); p != "" && p != "443" {
		return errors.New("update relay: redirect blocked")
	}
	if !updateRelayRedirectHosts[strings.ToLower(u.Hostname())] {
		return errors.New("update relay: redirect host blocked")
	}
	return nil
}

func writeRelayHeader(w io.Writer, status int, meta string) error {
	if len(meta) > updateRelayMaxMeta {
		meta = meta[:updateRelayMaxMeta]
	}
	hdr := make([]byte, 4+len(meta))
	binary.BigEndian.PutUint16(hdr[0:2], uint16(status))
	binary.BigEndian.PutUint16(hdr[2:4], uint16(len(meta)))
	copy(hdr[4:], meta)
	_, err := w.Write(hdr)
	return err
}

func serveUpdateRelay(st *rift.Stream) {
	defer st.CloseWrite()
	select {
	case updateRelaySem <- struct{}{}:
		defer func() { <-updateRelaySem }()
	case <-time.After(2 * time.Second):
		_ = writeRelayHeader(st, 0, "update relay busy")
		return
	}

	var reqHdr [3]byte
	if _, err := io.ReadFull(st, reqHdr[:]); err != nil {
		return
	}
	flags := reqHdr[0]
	if flags != updateRelayFlagGet && flags != updateRelayFlagHead {
		_ = writeRelayHeader(st, 0, "update relay: invalid flag")
		return
	}
	urlLen := int(binary.BigEndian.Uint16(reqHdr[1:3]))
	if urlLen < 1 || urlLen > updateRelayMaxURL {
		_ = writeRelayHeader(st, 0, "update relay: invalid URL length")
		return
	}
	urlBuf := make([]byte, urlLen)
	if _, err := io.ReadFull(st, urlBuf); err != nil {
		return
	}
	rawURL := string(urlBuf)
	if _, err := validateUpdateRelayURL(rawURL); err != nil {
		_ = writeRelayHeader(st, 0, err.Error())
		return
	}

	headOnly := flags == updateRelayFlagHead
	timeout := updateRelayGetTimeout
	if headOnly {
		timeout = updateRelayHeadTimeout
	}
	var client *http.Client
	if updateRelayHTTPClient != nil {
		client = updateRelayHTTPClient(headOnly)
	} else {
		client = &http.Client{Timeout: timeout}
		if headOnly {
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		} else {
			client.CheckRedirect = validateUpdateRelayRedirect
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		_ = writeRelayHeader(st, 0, err.Error())
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		_ = writeRelayHeader(st, 0, err.Error())
		return
	}
	defer resp.Body.Close()

	if headOnly {
		_ = writeRelayHeader(st, resp.StatusCode, resp.Header.Get("Location"))
		return
	}
	if err := writeRelayHeader(st, resp.StatusCode, ""); err != nil {
		return
	}
	if resp.StatusCode == http.StatusOK {
		_, _ = io.Copy(st, io.LimitReader(resp.Body, updateRelayMaxBytes))
	}
}

type relayReadCloser struct {
	st   *rift.Stream
	stop func() bool
	once sync.Once
}

func (r *relayReadCloser) Read(p []byte) (int, error) {
	return r.st.Read(p)
}

func (r *relayReadCloser) Close() error {
	r.once.Do(func() {
		if r.stop != nil {
			r.stop()
		}
		r.st.Reset()
	})
	return nil
}

func dialUpdateRelay(ctx context.Context, tun *tunnel, rawURL string, headOnly bool) (int, string, io.ReadCloser, error) {
	if _, err := validateUpdateRelayURL(rawURL); err != nil {
		return 0, "", nil, err
	}
	if tun == nil {
		return 0, "", nil, errors.New("no tunnel yet")
	}
	sess := tun.pick()
	if sess == nil || !sess.Alive() {
		return 0, "", nil, errors.New("tunnel is not connected")
	}
	st, err := sess.OpenStream()
	if err != nil {
		return 0, "", nil, err
	}
	stop := context.AfterFunc(ctx, func() { st.Reset() })
	fail := func(err error) (int, string, io.ReadCloser, error) {
		stop()
		st.Reset()
		return 0, "", nil, err
	}

	flags := updateRelayFlagGet
	if headOnly {
		flags = updateRelayFlagHead
	}
	// Send port header + op + flags + urlLen + url in one write so older servers (< 5.1.2)
	// immediately receive >= 9 bytes and reset cleanly on the unknown op byte.
	req := make([]byte, 6+len(rawURL))
	binary.BigEndian.PutUint16(req[0:2], speedTestPort)
	req[2] = updateRelayOp
	req[3] = flags
	binary.BigEndian.PutUint16(req[4:6], uint16(len(rawURL)))
	copy(req[6:], rawURL)
	if _, err := st.Write(req); err != nil {
		return fail(err)
	}

	var hdr [4]byte
	if _, err := io.ReadFull(st, hdr[:]); err != nil {
		if errors.Is(err, io.EOF) || strings.Contains(strings.ToLower(err.Error()), "reset") {
			return fail(errors.New("exit server does not support update relay (needs 5.1.2+)"))
		}
		return fail(err)
	}
	status := int(binary.BigEndian.Uint16(hdr[0:2]))
	metaLen := int(binary.BigEndian.Uint16(hdr[2:4]))
	if metaLen > 2048 {
		return fail(errors.New("update relay: response metadata too large"))
	}
	var meta string
	if metaLen > 0 {
		mb := make([]byte, metaLen)
		if _, err := io.ReadFull(st, mb); err != nil {
			return fail(err)
		}
		meta = string(mb)
	}
	if status == 0 {
		if meta == "" {
			meta = "update relay failed on exit server"
		}
		return fail(errors.New(meta))
	}
	if headOnly || status != http.StatusOK {
		stop()
		st.Reset()
		return status, meta, nil, nil
	}
	return status, meta, &relayReadCloser{st: st, stop: stop}, nil
}

func updateRelayHandler(tun *tunnel) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rawURL := r.URL.Query().Get("url")
		mode := r.URL.Query().Get("mode")
		if mode == "" {
			mode = "get"
		}
		if mode != "get" && mode != "head" {
			http.Error(w, "invalid mode (want get or head)", http.StatusBadRequest)
			return
		}
		if _, err := validateUpdateRelayURL(rawURL); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		headOnly := mode == "head"
		status, meta, body, err := dialUpdateRelay(r.Context(), tun, rawURL, headOnly)
		if err != nil {
			w.Header().Set("X-Relay-Error", strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error()))
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if headOnly {
			w.Header().Set("X-Relay-Status", strconv.Itoa(status))
			if meta != "" {
				w.Header().Set("X-Relay-Location", meta)
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		defer body.Close()
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, body)
	}
}
