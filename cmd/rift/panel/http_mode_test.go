package panel

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPlainHTTPConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	h, err := HashPassword("secret12")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "panel.conf")
	cfg := &Config{Port: 34567, Path: "abcdefgh12345678", Title: "srv", User: "admin", PassHash: h, PlainHTTP: true}
	if err := cfg.SaveAs(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "http: on\n") {
		t.Fatalf("saved config missing http: on:\n%s", raw)
	}
	got, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if !got.PlainHTTP {
		t.Fatal("PlainHTTP did not round-trip")
	}
	if got.ACMEAuto {
		t.Fatal("PlainHTTP must disable ACMEAuto")
	}

	// Legacy config without http: remains HTTPS with ACMEAuto enabled.
	legacy := filepath.Join(dir, "legacy.conf")
	cfg2 := &Config{Port: 34568, Path: "abcdefgh12345678", Title: "srv", User: "admin", PassHash: h, ACMEAuto: true}
	if err := cfg2.SaveAs(legacy); err != nil {
		t.Fatal(err)
	}
	got2, err := LoadConfig(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if got2.PlainHTTP {
		t.Fatal("legacy config must default to HTTPS")
	}
	if !got2.ACMEAuto {
		t.Fatal("legacy config must keep ACMEAuto=true")
	}
}

func TestLoginCookieSecureMatchesProtocol(t *testing.T) {
	// Plain HTTP mode: Secure must be false so browsers store the session cookie on http://IP:port/
	sHTTP, _ := newTestServer(t, "")
	sHTTP.cfg.PlainHTTP = true
	api := "/" + testPath + "/api/"
	w := do(sHTTP, "POST", api+"login", `{"user":"owner","pass":"correct horse battery"}`, xr)
	if w.Code != 200 {
		t.Fatalf("http login: %d %s", w.Code, w.Body)
	}
	ck := w.Result().Cookies()
	if len(ck) != 1 || !ck[0].HttpOnly || ck[0].Secure || ck[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("http cookie = %+v, want HttpOnly=true Secure=false Strict", ck)
	}

	// HTTPS mode: Secure must remain true.
	sTLS, _ := newTestServer(t, "")
	sTLS.cfg.PlainHTTP = false
	w2 := do(sTLS, "POST", api+"login", `{"user":"owner","pass":"correct horse battery"}`, xr)
	if w2.Code != 200 {
		t.Fatalf("https login: %d %s", w2.Code, w2.Body)
	}
	ck2 := w2.Result().Cookies()
	if len(ck2) != 1 || !ck2[0].HttpOnly || !ck2[0].Secure || ck2[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("https cookie = %+v, want HttpOnly=true Secure=true Strict", ck2)
	}
}

func TestDPISafeAliases(t *testing.T) {
	fakePaired = true
	resetFakeCalls()
	setFakeKharej([]Kharej{{Host: "1.2.3.4", Via: []string{"t1"}, Online: true}})
	defer func() { fakePaired = false; setFakeKharej(nil); resetFakeCalls() }()

	s, _ := newTestServer(t, "")
	s.kh = fakeBE{}.Kharej()
	base := "/" + testPath + "/"

	if w := do(s, "GET", base+"links.js", "", nil); w.Code != http.StatusOK {
		t.Fatalf("GET links.js = %d, want 200", w.Code)
	}
	if w := do(s, "GET", base+"tunnels.js", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("GET tunnels.js = %d, want 404", w.Code)
	}

	ck := signIn(t, s, "")

	if w := do(s, "GET", api+"links/t1/ports", "", xr, ck); w.Code != http.StatusOK {
		t.Fatalf("GET api/links/t1/ports = %d %s", w.Code, w.Body)
	}

	if w := do(s, "POST", api+"links/t1/restart", `{}`, xr, ck); w.Code != http.StatusOK {
		t.Fatalf("POST api/links/t1/restart = %d %s", w.Code, w.Body)
	}

	if w := do(s, "POST", api+"links/t1/delete", `{}`, xr, ck); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "reauth") {
		t.Fatalf("POST api/links/t1/delete without password = %d %s, want 403 reauth", w.Code, w.Body)
	}
	if w := do(s, "POST", api+"links/t1/delete", `{"password":"correct horse battery"}`, xr, ck); w.Code == http.StatusForbidden {
		t.Fatalf("POST api/links/t1/delete with password = %d %s, want non-403", w.Code, w.Body)
	}

	resetFakeCalls()
	if w := do(s, "POST", api+"kharej/1.2.3.4/unit", `{"name":"k1","action":"restart"}`, xr, ck); w.Code != http.StatusOK || len(getFakeCalls()) != 1 {
		t.Fatalf("POST api/kharej/1.2.3.4/unit = %d %s calls=%v", w.Code, w.Body, getFakeCalls())
	}
}

func TestWebAssetsNoTunnelInHTTPPaths(t *testing.T) {
	checks := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(?:href|src)\s*=\s*["']([^"']+)["']`),
		regexp.MustCompile(`(?i)\bfrom\s+["'](\./[^"']+)["']`),
		regexp.MustCompile(`(?i)\b(?:api|act|get)\s*\(\s*["']([^"']+)["']`),
		regexp.MustCompile(`(?i)\bK\([^)]*\)\s*\+\s*["']([^"']+)["']`),
		regexp.MustCompile(`(?i)\bconst\s+P\s*=\s*[^=>]+=>\s*["']([^"']+)["']`),
	}
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(d.Name()), "tunnel") {
			t.Errorf("web asset name contains %q: %s", "tunnel", p)
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".html" && ext != ".js" {
			return nil
		}
		raw, err := fs.ReadFile(webFS, p)
		if err != nil {
			return err
		}
		text := string(raw)
		for _, re := range checks {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				if strings.Contains(strings.ToLower(m[1]), "tunnel") {
					t.Errorf("%s has HTTP path containing %q: %s", p, "tunnel", m[0])
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk webFS: %v", err)
	}
}

type roleTestBE struct {
	fakeBE
	ip string
}

func (b roleTestBE) Host() Host {
	return Host{Name: "ip-172-26-14-26", Version: "1.0.0", IP: b.ip, Role: ""}
}

func TestRoleAutoDetectAndSwitch(t *testing.T) {
	s, _ := newTestServer(t, "")
	s.be = roleTestBE{ip: "198.51.100.7"}
	s.geo.mu.Lock()
	s.geo.m["198.51.100.7"] = Geo{CC: "SE", City: "Stockholm"}
	s.geo.mu.Unlock()
	if h := s.hostSnapshot(); h.Role != "kharej" || !h.RoleAuto {
		t.Fatalf("SE geo snapshot = role:%q auto:%v, want kharej/true", h.Role, h.RoleAuto)
	}

	s.be = roleTestBE{ip: "203.0.113.9"}
	s.geo.mu.Lock()
	s.geo.m["203.0.113.9"] = Geo{CC: "IR", City: "Tehran"}
	s.geo.mu.Unlock()
	if h := s.hostSnapshot(); h.Role != "iran" || !h.RoleAuto {
		t.Fatalf("IR geo snapshot = role:%q auto:%v, want iran/true", h.Role, h.RoleAuto)
	}

	ck := signIn(t, s, "")
	if w := do(s, "PUT", api+"settings/role", `{"role":"kharej"}`, xr, ck); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"kharej"`) {
		t.Fatalf("PUT settings/role kharej = %d %s", w.Code, w.Body)
	}
	if w := do(s, "PUT", api+"settings/role", `{"role":"bogus"}`, xr, ck); w.Code != http.StatusBadRequest {
		t.Fatalf("PUT settings/role bogus = %d %s, want 400", w.Code, w.Body)
	}
}

func TestCheckPortsAndApiNewRejectsBusy(t *testing.T) {
	prev := fakeCheckPorts
	resetFakeCalls()
	defer func() { fakeCheckPorts = prev; resetFakeCalls() }()
	fakeCheckPorts = func(mapSpec string, panelPort int) []PortCheck {
		if strings.Contains(mapSpec, "52412") {
			return []PortCheck{{Spec: "52412", Local: 52412, Target: 52412, Proto: "tcp", Free: false, Reason: "used by web panel"}}
		}
		return []PortCheck{{Spec: mapSpec, Local: 443, Target: 443, Proto: "tcp", Free: true, Reason: "available"}}
	}
	fakePaired = true
	setFakeKharej([]Kharej{{Host: "1.2.3.4", Via: []string{"t1"}, Online: true}})
	defer func() { fakePaired = false; setFakeKharej(nil) }()

	s, _ := newTestServer(t, "")
	s.kh = fakeBE{}.Kharej()
	ck := signIn(t, s, "")

	w := do(s, "POST", api+"ports/check", `{"map":"52412"}`, xr, ck)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":false`) || !strings.Contains(w.Body.String(), "used by web panel") {
		t.Fatalf("POST ports/check busy = %d %s", w.Code, w.Body)
	}

	w2 := do(s, "POST", api+"ports/check", `{"map":"443"}`, xr, ck)
	if w2.Code != http.StatusOK || !strings.Contains(w2.Body.String(), `"ok":true`) {
		t.Fatalf("POST ports/check free = %d %s", w2.Code, w2.Body)
	}

	w3 := do(s, "POST", api+"new", `{"where":"both","via":"1.2.3.4","map":"52412","carrier":"auto"}`, xr, ck)
	if w3.Code != http.StatusConflict || !strings.Contains(w3.Body.String(), "used by web panel") {
		t.Fatalf("POST api/new busy = %d %s, want 409", w3.Code, w3.Body)
	}
	if len(getFakeCalls()) != 0 {
		t.Fatalf("api/new must reject busy port before calling KharejCreate: calls=%v", getFakeCalls())
	}
}

func TestFaviconAndRiftTitle(t *testing.T) {
	s, _ := newTestServer(t, "")
	s.cfg.Title = "ip-172-26-14-26"
	base := "/" + testPath + "/"

	wf := do(s, "GET", base+"favicon.svg", "", nil)
	if wf.Code != http.StatusOK || !strings.Contains(wf.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("GET favicon.svg = %d %q", wf.Code, wf.Header().Get("Content-Type"))
	}

	wi := do(s, "GET", base, "", nil)
	body := wi.Body.String()
	if wi.Code != http.StatusOK {
		t.Fatalf("GET index = %d", wi.Code)
	}
	if !strings.Contains(body, "<title>Rift</title>") {
		t.Fatalf("index title not normalized to Rift: %s", body[:min(len(body), 400)])
	}
	if strings.Contains(body, "ip-172-26-14-26") {
		t.Fatalf("index leaked cloud hostname ip-172-26-14-26")
	}
	if !strings.Contains(body, `href="favicon.svg"`) {
		t.Fatalf("index missing favicon.svg link")
	}
}
