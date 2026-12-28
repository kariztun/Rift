package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kariztun/rift/rift"
)

func TestValidateUpdateRelayURL(t *testing.T) {
	okURLs := []string{
		"https://github.com/kariztun/rift/releases/latest",
		"https://github.com/kariztun/rift/releases/latest/download/SHA256SUMS",
		"https://github.com/kariztun/rift/releases/latest/download/rift-linux-amd64",
		"https://github.com/kariztun/rift/releases/download/v5.1.2/install.sh",
		"https://raw.githubusercontent.com/kariztun/rift/main/install.sh",
		"https://raw.githubusercontent.com/owner/repo/refs/tags/v5.1.2/install.sh",
	}
	for _, u := range okURLs {
		if _, err := validateUpdateRelayURL(u); err != nil {
			t.Errorf("validateUpdateRelayURL(%q) unexpected error: %v", u, err)
		}
	}

	badURLs := []string{
		"",
		"http://github.com/kariztun/rift/releases/latest",
		"https://example.com/kariztun/rift/releases/latest",
		"https://127.0.0.1/latest",
		"https://169.254.169.254/latest/meta-data/",
		"https://user:pass@github.com/kariztun/rift/releases/latest",
		"https://github.com:8443/kariztun/rift/releases/latest",
		"https://github.com/kariztun/rift/releases/latest?foo=bar",
		"https://github.com/kariztun/rift/releases/latest#frag",
		"https://github.com/kariztun/rift/releases/../archive/main.tar.gz",
		"https://raw.githubusercontent.com/kariztun/rift/main/secret.txt",
		"https://github.com/kariztun/rift/releases/latest\r\nX-Bad: 1",
		"https://github.com/kariztun/rift/releases/download/v1/" + strings.Repeat("a", 600),
	}
	for _, u := range badURLs {
		if _, err := validateUpdateRelayURL(u); err == nil {
			t.Errorf("validateUpdateRelayURL(%q) accepted forbidden URL", u)
		}
	}
}

func newUpdateRelayRig(t *testing.T) *tunnel {
	t.Helper()
	key := []byte("update-relay-test-key")
	us, err := rift.NewUDPServer("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := rift.NewServer(rift.Config{Key: key}, us)
	t.Cleanup(srv.Close)
	go func() {
		for s := range srv.New {
			go func(sess *rift.Session) {
				for {
					st, err := sess.Accept()
					if err != nil {
						return
					}
					go func(st *rift.Stream) {
						var hdr [2]byte
						if _, err := io.ReadFull(st, hdr[:]); err != nil {
							st.Reset()
							return
						}
						if binary.BigEndian.Uint16(hdr[:]) == speedTestPort {
							serveSpeedTest(st)
						} else {
							st.Reset()
						}
					}(st)
				}
			}(s)
		}
	}()

	uc, err := rift.NewUDPClient(us.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cl, err := rift.NewSession(rift.Config{Key: key, PingEvery: 200 * time.Millisecond}, uc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })

	deadline := time.Now().Add(5 * time.Second)
	for !cl.Alive() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !cl.Alive() {
		t.Fatal("loopback tunnel did not become alive")
	}
	return newTunnel([]*rift.Session{cl})
}

func TestUpdateRelayEndToEnd(t *testing.T) {
	payload := bytes.Repeat([]byte("rift-update-512-"), 4096)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/kariztun/rift/releases/latest":
			http.Redirect(w, r, "https://github.com/kariztun/rift/releases/tag/v5.1.2", http.StatusFound)
		case "/kariztun/rift/releases/latest/download/rift-linux-amd64":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	ghURL, _ := url.Parse(gh.URL)

	oldAllow, oldCli := updateRelayAllowTestURL, updateRelayHTTPClient
	updateRelayAllowTestURL = func(u *url.URL) bool { return u.Host == ghURL.Host }
	updateRelayHTTPClient = func(headOnly bool) *http.Client {
		c := &http.Client{Timeout: 10 * time.Second}
		if headOnly {
			c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
		return c
	}
	defer func() {
		updateRelayAllowTestURL = oldAllow
		updateRelayHTTPClient = oldCli
	}()

	tun := newUpdateRelayRig(t)
	h := updateRelayHandler(tun)
	guarded := func(w http.ResponseWriter, r *http.Request) {
		if crossSiteRequest(r) {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		h(w, r)
	}

	// 1. Cross-site guard refuses browser cross-site calls.
	cw := httptest.NewRecorder()
	cr := httptest.NewRequest("GET", "/update-relay?mode=head&url="+url.QueryEscape(gh.URL+"/kariztun/rift/releases/latest"), nil)
	cr.Host = "127.0.0.1:19750"
	cr.Header.Set("Sec-Fetch-Site", "cross-site")
	guarded(cw, cr)
	if cw.Code != http.StatusForbidden {
		t.Fatalf("cross-site status = %d, want 403", cw.Code)
	}

	// 2. HEAD mode returns redirect status and Location without following redirect.
	hw := httptest.NewRecorder()
	hr := httptest.NewRequest("GET", "/update-relay?mode=head&url="+url.QueryEscape(gh.URL+"/kariztun/rift/releases/latest"), nil)
	hr.Host = "127.0.0.1:19750"
	guarded(hw, hr)
	if hw.Code != http.StatusOK || hw.Header().Get("X-Relay-Status") != "302" ||
		hw.Header().Get("X-Relay-Location") != "https://github.com/kariztun/rift/releases/tag/v5.1.2" {
		t.Fatalf("head relay wrong: code=%d status=%q loc=%q body=%q",
			hw.Code, hw.Header().Get("X-Relay-Status"), hw.Header().Get("X-Relay-Location"), hw.Body.String())
	}

	// 3. GET mode streams binary payload byte-for-byte over the live session.
	gw := httptest.NewRecorder()
	gr := httptest.NewRequest("GET", "/update-relay?mode=get&url="+url.QueryEscape(gh.URL+"/kariztun/rift/releases/latest/download/rift-linux-amd64"), nil)
	gr.Host = "127.0.0.1:19750"
	guarded(gw, gr)
	if gw.Code != http.StatusOK || !bytes.Equal(gw.Body.Bytes(), payload) {
		t.Fatalf("get relay mismatch: code=%d got=%d bytes want=%d bytes", gw.Code, gw.Body.Len(), len(payload))
	}

	// 4. Built-in speed test ('D'/'U') still works on the same session and port 0 handler.
	done := make(chan struct{})
	res := runSpeedTest(tun, "down", 64<<10, 1, done)
	if !res.OK {
		t.Fatalf("speedtest down after relay failed: %+v", res)
	}
	resUp := runSpeedTest(tun, "up", 64<<10, 1, done)
	if !resUp.OK {
		t.Fatalf("speedtest up after relay failed: %+v", resUp)
	}
}
