package panel

import (
	"net/http"
	"os"
	"path/filepath"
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
