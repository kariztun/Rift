package mgr

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSumsVerify(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	sums := []byte("abc123  install.sh\n")
	h := sha256.Sum256(sums)
	sig, _ := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, h[:])
	if !sumsVerify(sums, sig, pub) {
		t.Error("good signature rejected")
	}
	if sumsVerify([]byte("abc124  install.sh\n"), sig, pub) {
		t.Error("tampered sums accepted")
	}
	if sumsVerify(sums, sig, "") {
		t.Error("a throwaway key's signature must not pass the pinned key")
	}
	if !sumsHas(sums, "install.sh", "abc123") || sumsHas(sums, "install.sh", "abc12") || sumsHas(sums, "rift", "abc123") {
		t.Error("sumsHas must match the exact line")
	}
}

func TestApplyUpdateProxy(t *testing.T) {
	for _, c := range []struct{ in, prefix, proxy string }{
		{"https://ghproxy.net/", "https://ghproxy.net/", ""},
		{"socks5h://127.0.0.1:1080", "", "socks5h://127.0.0.1:1080"},
		{"http://10.0.0.1:3128", "", "http://10.0.0.1:3128"},
		{"http://mirror.example/gh", "http://mirror.example/gh/", ""},
		{"127.0.0.1:8080", "", "http://127.0.0.1:8080"},
		{"https://user:pw@proxy.example:443", "", "https://user:pw@proxy.example:443"},
		{"", "", ""},
	} {
		applyUpdateProxy(c.in)
		if uURLPrefix != c.prefix || uProxy != c.proxy {
			t.Errorf("%q: prefix=%q proxy=%q, want %q %q", c.in, uURLPrefix, uProxy, c.prefix, c.proxy)
		}
	}
}

func TestDownloadVerifiedBundleViaTunnels(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		arch = "amd64"
	}
	binName := "rift-linux-" + arch
	instBytes := []byte("#!/usr/bin/env bash\necho ok\n")
	binBytes := []byte("fake-elf-payload-5.1.2")
	sumHex := func(b []byte) string {
		s := sha256.Sum256(b)
		const hexDigits = "0123456789abcdef"
		out := make([]byte, 64)
		for i, v := range s {
			out[i*2] = hexDigits[v>>4]
			out[i*2+1] = hexDigits[v&0x0f]
		}
		return string(out)
	}
	sums := []byte(sumHex(instBytes) + "  install.sh\n" + sumHex(binBytes) + "  " + binName + "\n")
	h := sha256.Sum256(sums)
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, h[:])
	if err != nil {
		t.Fatal(err)
	}

	// Tunnel 1 simulates a pre-5.1.2 exit server (returns 502).
	t1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Relay-Error", "exit server does not support update relay")
		http.Error(w, "unsupported", http.StatusBadGateway)
	}))
	defer t1.Close()

	// Tunnel 2 serves a valid RSA-signed release bundle.
	tamper := false
	t2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("url")
		switch {
		case strings.HasSuffix(u, "/SHA256SUMS"):
			w.Write(sums)
		case strings.HasSuffix(u, "/SHA256SUMS.sig"):
			w.Write(sig)
		case strings.HasSuffix(u, "/install.sh"):
			w.Write(instBytes)
		case strings.HasSuffix(u, "/"+binName):
			if tamper {
				w.Write([]byte("tampered"))
				return
			}
			w.Write(binBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer t2.Close()

	oldList := listLiveUpdateTunnels
	defer func() { listLiveUpdateTunnels = oldList }()
	listLiveUpdateTunnels = func(string) []tunnelRelayCand {
		return []tunnelRelayCand{
			{Name: "old", Metrics: strings.TrimPrefix(t1.URL, "http://"), RTT: 40},
			{Name: "good", Metrics: strings.TrimPrefix(t2.URL, "http://"), RTT: 90},
		}
	}

	udir := t.TempDir()
	bdir, used, had, err := downloadVerifiedBundleViaTunnels(udir, "", "", arch, pub)
	if err != nil || !had || used != "good" {
		t.Fatalf("expected failover to 'good': bdir=%q used=%q had=%v err=%v", bdir, used, had, err)
	}
	if got, _ := os.ReadFile(filepath.Join(bdir, binName)); string(got) != string(binBytes) {
		t.Fatalf("unexpected binary payload: %q", got)
	}

	// Tampered asset must be rejected.
	tamper = true
	if _, _, _, err := downloadVerifiedBundleViaTunnels(t.TempDir(), "", "", arch, pub); err == nil {
		t.Fatal("tampered binary was accepted")
	}
}

func TestLatestVersionViaTunnelFallback(t *testing.T) {
	tSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/update-relay" || r.URL.Query().Get("mode") != "head" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("X-Relay-Status", "302")
		w.Header().Set("X-Relay-Location", "https://github.com/kariztun/rift/releases/tag/v5.9.9")
		w.WriteHeader(http.StatusOK)
	}))
	defer tSrv.Close()

	oldList := listLiveUpdateTunnels
	oldProxy := uProxy
	oldPrefix := uURLPrefix
	defer func() {
		listLiveUpdateTunnels = oldList
		uProxy, uURLPrefix = oldProxy, oldPrefix
	}()
	// Point direct lookup at an unreachable local address so fallback triggers immediately.
	t.Setenv("RIFT_PROXY", "http://127.0.0.1:1/")
	t.Setenv("RIFT_CURL_PROXY", "")
	listLiveUpdateTunnels = func(string) []tunnelRelayCand {
		return []tunnelRelayCand{{Name: "UK", Metrics: strings.TrimPrefix(tSrv.URL, "http://"), RTT: 80}}
	}

	if got := LatestVersion(); got != "5.9.9" {
		t.Fatalf("LatestVersion() = %q, want 5.9.9", got)
	}
}

func TestUninstallRemovesRprobeAndSilencesMissingHeal(t *testing.T) {
	base := t.TempDir()
	confDir := filepath.Join(base, "conf")
	runDir := filepath.Join(base, "run")
	binDir := filepath.Join(base, "bin")
	unitsDir := filepath.Join(base, "units")
	for _, d := range []string{confDir, runDir, binDir, unitsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RIFT_UNIT_DIR", unitsDir)
	t.Setenv("RIFT_RPROBE_BIN", "")
	oldP, oldNI, oldOut, oldErr, oldSys := P, NonInteractive, Stdout, Stderr, sysdRun
	defer func() {
		P, NonInteractive, Stdout, Stderr, sysdRun = oldP, oldNI, oldOut, oldErr, oldSys
	}()
	bin := filepath.Join(binDir, "rift")
	rprobe := filepath.Join(binDir, "rprobe")
	rprobePrev := rprobe + ".prev"
	autoOptTimer := filepath.Join(unitsDir, "rift-auto-optimize.timer")
	for _, f := range []string{bin, rprobe, rprobePrev, autoOptTimer} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	P = Paths{
		Prefix:     "rift",
		Conf:       confDir,
		Run:        runDir,
		Bin:        bin,
		EngineBin:  bin,
		Mgr:        filepath.Join(binDir, "mgr"),
		Heal:       "rift-heal",
		DaemonUnit: "riftd.service",
		Sandbox:    true,
	}
	NonInteractive = true
	var calls []string
	sysdRun = func(args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	var outBuf, errBuf bytes.Buffer
	Stdout, Stderr = &outBuf, &errBuf

	if !uninstallAll() {
		t.Fatalf("uninstallAll returned false; out=%s err=%s", outBuf.String(), errBuf.String())
	}
	if strings.Contains(errBuf.String(), "Failed to disable unit") || strings.Contains(errBuf.String(), "does not exist") {
		t.Fatalf("unexpected stderr noise: %q", errBuf.String())
	}
	for _, f := range []string{bin, rprobe, rprobePrev, autoOptTimer} {
		if fileExists(f) {
			t.Errorf("expected %s to be removed", f)
		}
	}
	for _, c := range calls {
		if strings.Contains(c, "rift-heal.timer") {
			t.Errorf("should not disable missing rift-heal.timer, got call %q", c)
		}
	}
}
