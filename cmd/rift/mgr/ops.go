package mgr

// Update, offline bundle, roll back, uninstall and auto-heal: ports of the bash
// update, bundle_cmd, rollback, uninstall_all, heal and restart_stale. The
// release check is done in Go (RSA PKCS#1 v1.5 over SHA-256, the same
// signature `openssl dgst -sha256 -verify` checks) with the pinned key.

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

func init() {
	Register("update", func(a ...string) int { return b2i(update(a)) })
	Register("rollback", func(a ...string) int { rollback(hasFlag(a, "--yes")); return 0 })
	Register("uninstall_all", func(a ...string) int { return b2i(uninstallAll()) })
	Register("bundle_cmd", func(a ...string) int { return b2i(bundleCmd(arg(a, 0), arg(a, 1))) })
	Register("heal", func(a ...string) int { heal(); return 0 })
	Register("wizard_kharej_auto", func(a ...string) int {
		r := wizardKharejAuto(arg(a, 0), autoWizardOpts{Name: NI.Name, CDN: NI.CDN,
			Addr: NI.Addr, Ports: NI.Ports, Extended: NI.Extended})
		if r.Error != nil {
			return errRC(r.Error)
		}
		ok := showToken(r.Name) // the wizard ends on the token Iran needs
		if ok && NonInteractive {
			Say("TUNNEL=" + r.Name) // bash 4164: the unattended epilogue
			Say("TOKEN=" + r.Token)
		}
		return b2i(ok)
	})
}

// sigPub is the pinned release-signing key (the same one rift-manager and
// install.sh carry).
const sigPub = `-----BEGIN PUBLIC KEY-----
MIIBojANBgkqhkiG9w0BAQEFAAOCAY8AMIIBigKCAYEA5tRPfUGFbJEpDqHTU7Go
EDuUbTPKcWOA1rH4oAFpbjZYyS9xtZSt7OPHg9cC2qOVvUgPqB+pSrEpjnjnsZCd
fGxoR8/U/ftJL1LnN42C2XXzJDpUsbYtFEeI1LKLHsmvIISwVFX1d2Pw3JQCMxNp
Nx0biCJizCT6wLmuhmt10AxP4ksxWS3rJ56bRonXRbVpBLlmovT0Bgq830fkYMbc
xlcDZsVmpeEvZ1CgJJC4FBfxJfft2NqAbGc1YQ6+zg+Bh7G4Vqzw1k+9T7P7BAID
UrcfO+DddsfpriqTh6Q+zLxoP2k79M5kbhpSKKYLNIgFR66lLjXoSa1LngFw2Bk+
H+K4fkc/xb0g7NHYG/buA1Lppon2URwte/bUoFS2o7T7jbCLMmZKVF6YgoYBb0IH
5jn/r3MjHVL6sSqoEurM5603qOv1h4QBz+DgrGywSUDZUX3BCsdxtQS5UPEFqnGw
7jzudXelVEu9wJYpM8c48EWClT9e2KhZ0asNhuRkqjvHAgMBAAE=
-----END PUBLIC KEY-----`

func repo() string { return envOr("RIFT_REPO", "kariztun/rift") }

// sumsVerify checks sig over the SHA256SUMS file with the pinned key (or pubPEM).
func sumsVerify(sums, sig []byte, pubPEM string) bool {
	if pubPEM == "" {
		pubPEM = sigPub
	}
	blk, _ := pem.Decode([]byte(pubPEM))
	if blk == nil {
		return false
	}
	k, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return false
	}
	rk, ok := k.(*rsa.PublicKey)
	if !ok {
		return false
	}
	h := sha256.Sum256(sums)
	return rsa.VerifyPKCS1v15(rk, crypto.SHA256, h[:], sig) == nil
}

// sumsHas: SHA256SUMS lists name with exactly this sha.
func sumsHas(sums []byte, name, sha string) bool {
	for _, l := range strings.Split(string(sums), "\n") {
		if strings.TrimRight(l, "\r") == sha+"  "+name {
			return true
		}
	}
	return false
}

func fileSHA(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// ---- update proxy (bash update_proxy_env / apply_update_proxy) ----

var (
	uURLPrefix string // mirror prefix put in front of every URL
	uProxy     string // proxy URL for the HTTP client
)

var (
	proxyHTTPRe  = regexp.MustCompile(`^http://([^/]*@)?(\[[0-9a-fA-F:]+\]|[^/:]+):[0-9]{1,5}/?$`)
	proxyHTTPSRe = regexp.MustCompile(`^https://([^/]*@|(127\.|localhost|\[::1\])[^/]*(:[0-9]{1,5})?/?$)`)
	proxyBareRe  = regexp.MustCompile(`^(\[[0-9a-fA-F:]+\]|[^/:]+):[0-9]{1,5}$`)
)

// applyUpdateProxy sorts a Settings value into a mirror prefix or a proxy.
func applyUpdateProxy(v string) {
	uURLPrefix, uProxy = "", ""
	switch {
	case v == "":
	case strings.HasPrefix(v, "socks"):
		uProxy = v
	case strings.HasPrefix(v, "http://"):
		if proxyHTTPRe.MatchString(v) {
			uProxy = strings.TrimSuffix(v, "/")
		} else {
			uURLPrefix = strings.TrimSuffix(v, "/") + "/"
		}
	case strings.HasPrefix(v, "https://"):
		if proxyHTTPSRe.MatchString(v) {
			uProxy = strings.TrimSuffix(v, "/")
		} else {
			uURLPrefix = strings.TrimSuffix(v, "/") + "/"
		}
	case proxyBareRe.MatchString(v):
		uProxy = "http://" + v
	default:
		uURLPrefix = strings.TrimSuffix(v, "/") + "/"
	}
}

// updateMirrors are public GitHub prefix mirrors an update tries in turn when github.com itself fails (Iran
// filters it, 4.0.5). Each file is still checked against SHA256SUMS signed by the pinned release key, so a
// mirror cannot change what gets installed; it can only fail.
var updateMirrors = []string{"https://ghfast.top/", "https://gh-proxy.com/", "https://ghproxy.net/", "https://github.moeyy.xyz/"}

// mirrorCandidates: the configured mirror or proxy alone when Settings or the environment set one, else direct
// first and then each built-in mirror.
func mirrorCandidates() []string {
	if uURLPrefix != "" || uProxy != "" {
		return []string{uURLPrefix}
	}
	return append([]string{""}, updateMirrors...)
}

func updateProxyEnv() {
	uURLPrefix, uProxy = os.Getenv("RIFT_PROXY"), os.Getenv("RIFT_CURL_PROXY")
	if uURLPrefix != "" {
		uURLPrefix = strings.TrimSuffix(uURLPrefix, "/") + "/"
	}
	if uURLPrefix == "" && uProxy == "" {
		applyUpdateProxy(ConfGet("update-proxy", ""))
	}
}

func updClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = 8 * time.Second
	tr.ResponseHeaderTimeout = 15 * time.Second
	if uProxy != "" {
		p := strings.Replace(uProxy, "socks5h://", "socks5://", 1) // Go's socks5 resolves on the proxy already
		if pu, err := url.Parse(p); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: tr, Timeout: 90 * time.Second}
}

// download fetches u to dst with 4 retries.
func download(dst, u string) error {
	return downloadTries(dst, u, 5)
}

func downloadTries(dst, u string, maxTries int) error {
	if maxTries < 1 {
		maxTries = 1
	}
	var last error
	for try := 0; try < maxTries; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * time.Second)
		}
		resp, err := updClient().Get(u)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			last = fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
			continue
		}
		f, err := os.Create(dst)
		if err != nil {
			resp.Body.Close()
			return err
		}
		_, err = io.Copy(f, resp.Body)
		resp.Body.Close()
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			return nil
		}
		last = err
	}
	return last
}

// ---- update-over-tunnel fallback (5.1.2) ----

type tunnelRelayCand struct {
	Name    string
	Metrics string
	RTT     float64
}

var listLiveUpdateTunnels = liveUpdateTunnelsDefault

func liveUpdateTunnelsDefault(prefer string) []tunnelRelayCand {
	files, _ := filepath.Glob(filepath.Join(P.Conf, "*.yml"))
	var out []tunnelRelayCand
	for _, f := range files {
		n := strings.TrimSuffix(filepath.Base(f), ".yml")
		if strings.HasSuffix(n, "-r") || isAutoExt(n) {
			continue
		}
		if Role(n) != "Iran" {
			continue
		}
		m := Cfg(n, "metrics")
		if m == "" {
			continue
		}
		st := linkStats(n)
		if st == nil || get(st, "alive") != "true" {
			continue
		}
		rtt := getF(st, "rtt_ms")
		if rtt <= 0 {
			rtt = getF(st, "srtt_ms")
		}
		if rtt <= 0 {
			rtt = 9999
		}
		out = append(out, tunnelRelayCand{Name: n, Metrics: m, RTT: rtt})
	}
	sort.Slice(out, func(i, j int) bool {
		if prefer != "" {
			if out[i].Name == prefer && out[j].Name != prefer {
				return true
			}
			if out[j].Name == prefer && out[i].Name != prefer {
				return false
			}
		}
		if out[i].RTT != out[j].RTT {
			return out[i].RTT < out[j].RTT
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func tunnelLoopbackClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // Never route loopback 127.0.0.1 metrics requests through an external proxy.
	return &http.Client{Transport: tr, Timeout: timeout}
}

func downloadViaTunnel(metricsAddr, dst, targetURL string) error {
	u := "http://" + metricsAddr + "/update-relay?mode=get&url=" + url.QueryEscape(targetURL)
	resp, err := tunnelLoopbackClient(3 * time.Minute).Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if re := resp.Header.Get("X-Relay-Error"); re != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, re)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func headViaTunnel(metricsAddr, targetURL string) (status int, location string, err error) {
	u := "http://" + metricsAddr + "/update-relay?mode=head&url=" + url.QueryEscape(targetURL)
	resp, err := tunnelLoopbackClient(15 * time.Second).Get(u)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if re := resp.Header.Get("X-Relay-Error"); re != "" {
			return 0, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, re)
		}
		return 0, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	status, _ = strconv.Atoi(resp.Header.Get("X-Relay-Status"))
	return status, resp.Header.Get("X-Relay-Location"), nil
}

func releaseBaseURL(versionTag string) string {
	base := "https://github.com/" + repo() + "/releases/latest/download"
	if versionTag != "" && versionTag != "latest" {
		tag := versionTag
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		base = "https://github.com/" + repo() + "/releases/download/" + tag
	}
	return base
}

func downloadVerifiedBundleViaTunnels(udir, preferTunnel, versionTag, arch, pubPEM string) (bundleDir, usedTunnel string, hadTunnels bool, err error) {
	if arch == "" {
		arch = runtime.GOARCH
	}
	if arch != "amd64" && arch != "arm64" {
		return "", "", false, fmt.Errorf("unsupported architecture %q", arch)
	}
	cands := listLiveUpdateTunnels(preferTunnel)
	if preferTunnel != "" {
		var matched []tunnelRelayCand
		for _, c := range cands {
			if c.Name == preferTunnel {
				matched = append(matched, c)
				break
			}
		}
		if len(matched) == 0 {
			return "", "", false, fmt.Errorf("tunnel '%s' is not a live entry tunnel", preferTunnel)
		}
		cands = matched
	}
	if len(cands) == 0 {
		return "", "", false, fmt.Errorf("no live entry tunnel available")
	}
	base := releaseBaseURL(versionTag)
	binName := "rift-linux-" + arch
	files := []string{"SHA256SUMS", "SHA256SUMS.sig", "install.sh", binName}
	var lastErr error
	for _, c := range cands {
		sub := filepath.Join(udir, "tun-"+c.Name)
		_ = os.RemoveAll(sub)
		if err := os.MkdirAll(sub, 0o700); err != nil {
			lastErr = err
			continue
		}
		var dlErr error
		for _, fname := range files {
			if dlErr = downloadViaTunnel(c.Metrics, filepath.Join(sub, fname), base+"/"+fname); dlErr != nil {
				break
			}
		}
		if dlErr != nil {
			lastErr = fmt.Errorf("tunnel '%s': %w", c.Name, dlErr)
			_ = os.RemoveAll(sub)
			continue
		}
		sums, e1 := os.ReadFile(filepath.Join(sub, "SHA256SUMS"))
		sig, e2 := os.ReadFile(filepath.Join(sub, "SHA256SUMS.sig"))
		if e1 != nil || e2 != nil || !sumsVerify(sums, sig, pubPEM) {
			lastErr = fmt.Errorf("tunnel '%s': signature verification failed", c.Name)
			_ = os.RemoveAll(sub)
			continue
		}
		if !sumsHas(sums, "install.sh", fileSHA(filepath.Join(sub, "install.sh"))) ||
			!sumsHas(sums, binName, fileSHA(filepath.Join(sub, binName))) {
			lastErr = fmt.Errorf("tunnel '%s': checksum mismatch", c.Name)
			_ = os.RemoveAll(sub)
			continue
		}
		_ = os.Chmod(filepath.Join(sub, "install.sh"), 0o755)
		_ = os.Chmod(filepath.Join(sub, binName), 0o755)
		return sub, c.Name, true, nil
	}
	return "", "", true, lastErr
}

func downloadInstallScriptViaTunnels(dst, preferTunnel, versionTag string) (string, bool, error) {
	cands := listLiveUpdateTunnels(preferTunnel)
	if preferTunnel != "" {
		var matched []tunnelRelayCand
		for _, c := range cands {
			if c.Name == preferTunnel {
				matched = append(matched, c)
				break
			}
		}
		if len(matched) == 0 {
			return "", false, fmt.Errorf("tunnel '%s' is not a live entry tunnel", preferTunnel)
		}
		cands = matched
	}
	if len(cands) == 0 {
		return "", false, fmt.Errorf("no live entry tunnel available")
	}
	ref := "main"
	if versionTag != "" && versionTag != "latest" {
		tag := versionTag
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		ref = "refs/tags/" + tag
	}
	u := "https://raw.githubusercontent.com/" + repo() + "/" + ref + "/install.sh"
	var lastErr error
	for _, c := range cands {
		if err := downloadViaTunnel(c.Metrics, dst, u); err != nil {
			lastErr = fmt.Errorf("tunnel '%s': %w", c.Name, err)
			continue
		}
		if !startsWithShebang(dst) {
			lastErr = fmt.Errorf("tunnel '%s': invalid install.sh", c.Name)
			continue
		}
		return c.Name, true, nil
	}
	return "", true, lastErr
}

// spin shows a spinner line while fn runs (plain line without animation).
func spin(label string, fn func() error) error {
	if !UseAnim {
		Say("  " + label + "...")
		return fn()
	}
	done := make(chan error, 1)
	go func() { done <- fn() }()
	fr := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	CurHide()
	defer CurShow()
	for i := 0; ; i++ {
		select {
		case err := <-done:
			fmt.Fprint(Stdout, "\r\x1b[K")
			return err
		case <-time.After(100 * time.Millisecond):
			fmt.Fprintf(Stdout, "\r\x1b[K  %s%c%s %s", CYN, fr[i%len(fr)], RST, label)
		}
	}
}

// ---- update ----

func managerPath() string {
	return P.Mgr
}

func fileCksum(p string) string { return fileSHA(p) }

// update fetches install.sh from the latest release (or an offline bundle),
// checks it against the signed SHA256SUMS, runs it, then offers to restart
// tunnels still on the old binary.
func update(args []string) bool {
	from := ""
	viaTunnel := false
	viaTunnelName := ""
	verTag := ""
	var pass []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--from":
			if i+1 >= len(args) {
				Err("--from needs a path to a .tar.gz bundle or directory")
				return false
			}
			from = args[i+1]
			i++
		case strings.HasPrefix(a, "--from="):
			from = strings.TrimPrefix(a, "--from=")
		case a == "--via-tunnel":
			viaTunnel = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				viaTunnelName = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--via-tunnel="):
			viaTunnel = true
			viaTunnelName = strings.TrimPrefix(a, "--via-tunnel=")
		case a == "--version":
			if i+1 < len(args) {
				verTag = args[i+1]
				pass = append(pass, a, args[i+1])
				i++
			} else {
				pass = append(pass, a)
			}
		case strings.HasPrefix(a, "--version="):
			verTag = strings.TrimPrefix(a, "--version=")
			pass = append(pass, a)
		case from == "" && (dirHasInstaller(a) || strings.HasSuffix(a, ".tar.gz") || strings.HasSuffix(a, ".tgz")):
			from = a
		default:
			pass = append(pass, a)
		}
	}
	imgr := managerPath()
	var ienv []string
	udir, err := os.MkdirTemp("", "rift-update.*")
	if err != nil {
		Err("Cannot create a temporary directory")
		return false
	}
	defer os.RemoveAll(udir)
	if P.Sandbox {
		for _, a := range pass {
			if a == "--uninstall" {
				Err("Sandbox: use the manager's uninstall (Settings), not the installer's --uninstall (it removes the production units).")
				return false
			}
		}
		if err := os.MkdirAll(filepath.Dir(P.Bin), 0o755); err != nil {
			Err("Cannot create " + filepath.Dir(P.Bin))
			return false
		}
		Say(fmt.Sprintf("  Sandbox %s: the update writes only %s, %s and %s (not /usr/local/bin, not rift@.service).", P.Prefix, P.Bin, imgr, P.Conf))
		ienv = append(ienv, "RIFT_BIN="+P.Bin, "RIFT_MGR="+imgr, "RIFT_CONF="+P.Conf, "RIFT_UNIT="+filepath.Join(udir, "unit"), "RIFT_REQUIRE_SANDBOX=1")
	}
	updateProxyEnv()
	if uURLPrefix != "" {
		ienv = append(ienv, "RIFT_PROXY="+uURLPrefix)
	}
	if uProxy != "" {
		ienv = append(ienv, "RIFT_CURL_PROXY="+uProxy)
	}
	before, mbefore := BinVersion(), fileCksum(imgr)
	inst := filepath.Join(udir, "install.sh")
	switch {
	case from != "":
		dir, ok := resolveOfflineBundle(from, filepath.Join(udir, "bundle"))
		if !ok {
			return false
		}
		inst = filepath.Join(dir, "install.sh")
		if os.Getenv("RIFT_ALLOW_UNSIGNED_UPDATE") != "1" {
			sums, e1 := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
			sig, e2 := os.ReadFile(filepath.Join(dir, "SHA256SUMS.sig"))
			if e1 != nil || e2 != nil {
				Err("Offline bundle '" + from + "' is missing SHA256SUMS or SHA256SUMS.sig.")
				return false
			}
			if !sumsVerify(sums, sig, "") {
				Err("Signature verification failed on the bundle's SHA256SUMS.")
				return false
			}
			if !sumsHas(sums, "install.sh", fileSHA(inst)) {
				Err("install.sh checksum does not match signed SHA256SUMS.")
				return false
			}
			Ok("Offline bundle verified against the pinned release key")
		} else {
			Warn("RIFT_ALLOW_UNSIGNED_UPDATE=1: running offline installer without checking SHA256SUMS.sig.")
		}
		ienv = append(ienv, "RIFT_OFFLINE_DIR="+dir)
	case viaTunnel && os.Getenv("RIFT_ALLOW_UNSIGNED_UPDATE") == "1":
		Warn("RIFT_ALLOW_UNSIGNED_UPDATE=1: fetching the installer through a live tunnel without a signature check.")
		var usedTun string
		var tErr error
		if err := spin("Downloading the installer through a live tunnel", func() error {
			usedTun, _, tErr = downloadInstallScriptViaTunnels(inst, viaTunnelName, verTag)
			return tErr
		}); err != nil {
			Err("Tunnel update failed: " + err.Error())
			return false
		}
		Ok("Installer downloaded UNSIGNED through live tunnel '" + usedTun + "'")
	case viaTunnel:
		var bdir, usedTun string
		var tErr error
		if err := spin("Downloading update through a live tunnel", func() error {
			bdir, usedTun, _, tErr = downloadVerifiedBundleViaTunnels(udir, viaTunnelName, verTag, runtime.GOARCH, "")
			return tErr
		}); err != nil {
			Err("Tunnel update failed: " + err.Error())
			return false
		}
		inst = filepath.Join(bdir, "install.sh")
		ienv = append(ienv, "RIFT_OFFLINE_DIR="+bdir)
		Ok("Downloaded and verified update through live tunnel '" + usedTun + "'")
	case os.Getenv("RIFT_ALLOW_UNSIGNED_UPDATE") == "1":
		Warn("RIFT_ALLOW_UNSIGNED_UPDATE=1: fetching the installer without a signature check (only if you trust the source).")
		u := uURLPrefix + "https://raw.githubusercontent.com/" + repo() + "/main/install.sh"
		tries := 5
		if len(listLiveUpdateTunnels("")) > 0 {
			tries = 2
		}
		if err := spin("Downloading the installer", func() error { return downloadTries(inst, u, tries) }); err != nil || !startsWithShebang(inst) {
			if usedTun, hadTuns, tErr := downloadInstallScriptViaTunnels(inst, "", verTag); tErr == nil {
				Ok("Installer downloaded UNSIGNED through live tunnel '" + usedTun + "'")
			} else {
				if hadTuns {
					Warn("Tunnel update fallback failed: " + tErr.Error())
				}
				Err("Update failed (could not download the installer). If GitHub is blocked: " + P.Self + " update --from <bundle.tar.gz> or set an update proxy in Settings.")
				return false
			}
		} else {
			Ok("Installer downloaded UNSIGNED")
		}
	default:
		sumsP, sigP := filepath.Join(udir, "SHA256SUMS"), filepath.Join(udir, "SHA256SUMS.sig")
		var dlErr error
		verified := false
		viaTunOK := false
		tries := 5
		if len(listLiveUpdateTunnels("")) > 0 {
			tries = 2
		}
		for _, pre := range mirrorCandidates() {
			base := pre + "https://github.com/" + repo() + "/releases/latest/download"
			what := "Downloading the installer and its signature"
			if pre != uURLPrefix {
				what += " through " + pre
			}
			dlErr = spin(what, func() error {
				for _, f := range [][2]string{{inst, "install.sh"}, {sumsP, "SHA256SUMS"}, {sigP, "SHA256SUMS.sig"}} {
					if err := downloadTries(f[0], base+"/"+f[1], tries); err != nil {
						return err
					}
				}
				return nil
			})
			if dlErr == nil {
				sums, _ := os.ReadFile(sumsP)
				sig, _ := os.ReadFile(sigP)
				verified = sumsVerify(sums, sig, "") && sumsHas(sums, "install.sh", fileSHA(inst))
			}
			if verified {
				if pre != uURLPrefix { // the installer fetches the binaries through the same mirror
					uURLPrefix = pre
					ienv = append(ienv, "RIFT_PROXY="+pre)
				}
				break
			}
		}
		if !verified && len(listLiveUpdateTunnels("")) > 0 {
			var bdir, usedTun string
			var hadTuns bool
			var tErr error
			_ = spin("Direct and mirrors failed; trying live tunnel fallback", func() error {
				bdir, usedTun, hadTuns, tErr = downloadVerifiedBundleViaTunnels(udir, "", verTag, runtime.GOARCH, "")
				return tErr
			})
			if tErr == nil {
				inst = filepath.Join(bdir, "install.sh")
				ienv = append(ienv, "RIFT_OFFLINE_DIR="+bdir)
				verified = true
				viaTunOK = true
				Ok("Downloaded and verified update through live tunnel '" + usedTun + "'")
			} else if hadTuns {
				Warn("Tunnel update fallback failed: " + tErr.Error())
			}
		}
		if !verified {
			if dlErr != nil && IsTTY && !NonInteractive && os.Getenv("RIFT_U_RETRIED") == "" {
				Warn("Could not reach GitHub from this server.")
				Hint("Tip: on the exit server run '" + P.Self + " bundle', copy rift-offline-<arch>.tar.gz here, or enter an HTTP/SOCKS5 proxy or mirror.")
				if v := Ask("Proxy/mirror URL or path to offline .tar.gz (Enter = cancel)", ""); v != "" {
					os.Setenv("RIFT_U_RETRIED", "1")
					defer os.Unsetenv("RIFT_U_RETRIED")
					if fileExists(v) {
						return update(append([]string{"--from", v}, pass...))
					}
					if Confirm("Save '"+v+"' in Settings for future updates?", true) {
						_ = ConfSet("update-proxy", v)
					}
					applyUpdateProxy(v)
					os.Setenv("RIFT_PROXY", uURLPrefix)
					os.Setenv("RIFT_CURL_PROXY", uProxy)
					return update(pass)
				}
			}
			Hint("The latest release must ship install.sh with SHA256SUMS and SHA256SUMS.sig signed by the pinned key.")
			Err("Cannot verify the installer against the signed release; refusing to run it unverified. On filtered the entry hosts, build a signed bundle on the exit server (" + P.Self + " bundle) and run: " + P.Self + " update --from rift-offline-amd64.tar.gz")
			return false
		}
		if !viaTunOK {
			Ok("Installer verified against the signed release")
		}
	}
	keep := filepath.Join(udir, "manager.keep")
	_ = copyFile(imgr, keep, 0o755)
	cmd := exec.Command("bash", append([]string{inst}, pass...)...)
	cmd.Env = append(append(os.Environ(), ienv...), "RIFT_FROM_MANAGER=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		Err("The installer reported an error. Nothing was changed: still rift " + orStr(before, "?") + ".")
		return false
	}
	if P.Sandbox && fileExists(keep) {
		if b, _ := os.ReadFile(imgr); !strings.Contains(string(b), "RIFT_PREFIX") {
			_ = copyFile(keep, imgr, 0o755)
			Err("The new manager has no sandbox (RIFT_PREFIX) support; the previous manager was restored.")
			return false
		}
	}
	after := BinVersion()
	Ver = after
	fmt.Fprintln(Stdout)
	switch {
	case after == "":
		Err(P.Bin + " does not run after the update. Roll back from Tools → Roll back.")
		return false
	case after != before:
		Ok("rift updated: " + BOLD + orStr(before, "none") + " → " + after + RST)
	default:
		Ok("rift is already the latest release (" + BOLD + after + RST + ").")
	}
	if fileCksum(imgr) != mbefore {
		Ok("Manager updated.")
	}
	restartStale()
	return true
}

func dirHasInstaller(d string) bool { return fileExists(filepath.Join(d, "install.sh")) }

func startsWithShebang(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 2)
	n, _ := f.Read(b)
	return n == 2 && string(b) == "#!"
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// resolveOfflineBundle returns the directory holding install.sh: the path
// itself, or the archive extracted under dst.
func resolveOfflineBundle(src, dst string) (string, bool) {
	if dirHasInstaller(src) {
		if a, err := filepath.Abs(src); err == nil {
			return a, true
		}
		return src, true
	}
	if fileExists(src) && os.MkdirAll(dst, 0o700) == nil {
		if exec.Command("tar", "-xzf", src, "-C", dst).Run() == nil || exec.Command("tar", "-xf", src, "-C", dst).Run() == nil {
			if dirHasInstaller(dst) {
				return dst, true
			}
			ds, _ := os.ReadDir(dst)
			for _, d := range ds {
				if p := filepath.Join(dst, d.Name()); d.IsDir() && dirHasInstaller(p) {
					return p, true
				}
			}
		}
	}
	Err("No install.sh found in '" + src + "' (pass a rift-offline-<arch>.tar.gz archive or its extracted directory).")
	return "", false
}

// restartStale offers to restart tunnels still on the replaced binary and
// checks they switched.
func restartStale() bool {
	if DaemonActive() {
		if !isStale(P.DaemonUnit) {
			Ok("All running tunnels use rift " + BinVersion() + ".")
			return true
		}
		Warn(P.DaemonUnit + " is still running the OLD binary in RAM.")
		Hint("Restarting " + P.DaemonUnit + " reloads every tunnel on " + BinVersion() + " (open connections drop for a few seconds).")
		if !Confirm("Restart "+P.DaemonUnit+" now?", true) {
			Hint("Later: systemctl restart " + P.DaemonUnit + " (or Settings → Single-daemon).")
			return true
		}
		step("Restarting "+P.DaemonUnit, func() bool { return Systemctl("restart", P.DaemonUnit) == nil })
		cl := daemonClient()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if cl != nil {
				if _, err := cl.Health(); err == nil {
					break
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
		if isStale(P.DaemonUnit) {
			Err(P.DaemonUnit + " is still on the old binary (see: journalctl -u " + P.DaemonUnit + ").")
			return false
		}
		Ok(P.DaemonUnit + " now runs rift " + BinVersion() + ".")
		return true
	}
	st := staleTunnels()
	if len(st) == 0 {
		Ok("All running tunnels use rift " + BinVersion() + ".")
		return true
	}
	Warn("Still running the OLD binary: " + BOLD + strings.Join(st, " ") + RST)
	Hint("They switch to " + BinVersion() + " only after a restart. A restart drops open connections for a few seconds.")
	if !Confirm("Restart them now?", true) {
		Hint("Later: open the tunnel and restart it, or Tools → All tunnels → Restart all.")
		return true
	}
	for _, n := range st {
		step("Restarting "+Unit(n), func() bool { return autoForEachUnit(n, "restart") })
	}
	time.Sleep(time.Second)
	var bad []string
	for _, n := range st {
		if isStale(n) {
			bad = append(bad, n)
			continue
		}
		if IsAutoKharej(n) {
			for _, hu := range autoHelpers(n) {
				if IsActive(Unit(hu)) && isStale(hu) {
					bad = append(bad, n)
					break
				}
			}
		}
	}
	if len(bad) > 0 {
		Err("Still on the old binary: " + strings.Join(bad, " ") + " (see: journalctl -u " + P.Prefix + "@NAME)")
		return false
	}
	Ok("Tunnels now run rift " + BinVersion() + ".")
	return true
}

// ---- roll back ----

// rollback swaps rift.prev back in; yes skips the question (`rollback --yes`, the web panel's job).
func rollback(yes bool) {
	prev := P.Bin + ".prev"
	if !fileExists(prev) {
		Warn("No previous version saved.")
		return
	}
	pv, _ := exec.Command(prev, "-version").CombinedOutput()
	Say("  Current: " + BOLD + BinVersion() + RST + "    Previous: " + BOLD + strings.TrimSpace(string(pv)) + RST)
	fmt.Fprintln(Stdout)
	if !yes && !Confirm("Roll back to the previous version?", false) {
		return
	}
	rb := P.Bin + ".rb"
	if copyFile(P.Bin, rb, 0o755) != nil || os.Rename(prev, P.Bin) != nil || os.Rename(rb, prev) != nil {
		Err("Roll back failed; check " + P.Bin + " and " + prev + ".")
		return
	}
	if P.EngineBin != "" && P.EngineBin != P.Bin && fileExists(P.EngineBin+".prev") {
		eprev := P.EngineBin + ".prev"
		erb := P.EngineBin + ".rb"
		if copyFile(P.EngineBin, erb, 0o755) == nil && os.Rename(eprev, P.EngineBin) == nil {
			_ = os.Rename(erb, eprev)
		} else {
			_ = os.Remove(erb)
		}
	}
	Ver = BinVersion()
	Ok("Rolled back: rift is now " + BOLD + Ver + RST + ".")
	restartStale()
	panelRestartIfOn() // plan D4: every binary swap restarts a running panel
}

// ---- offline bundle ----

func bundleCmd(arch, out string) bool {
	if arch == "" {
		switch runtime.GOARCH {
		case "amd64", "arm64":
			arch = runtime.GOARCH
		default:
			Err("Specify architecture: " + P.Self + " bundle amd64  or  " + P.Self + " bundle arm64")
			return false
		}
	}
	if arch != "amd64" && arch != "arm64" {
		Err("Unsupported bundle architecture '" + arch + "' (use amd64 or arm64).")
		return false
	}
	if out == "" {
		wd, _ := os.Getwd()
		out = filepath.Join(wd, "rift-offline-"+arch+".tar.gz")
	}
	updateProxyEnv()
	base := uURLPrefix + "https://github.com/" + repo() + "/releases/latest/download"
	bdir, err := os.MkdirTemp("", "rift-bundle.*")
	if err != nil {
		Err("Cannot create a temporary directory.")
		return false
	}
	defer os.RemoveAll(bdir)
	sub := filepath.Join(bdir, "rift-offline-"+arch)
	_ = os.MkdirAll(sub, 0o755)
	listed := []string{"install.sh", "rift-linux-" + arch} // SHA256SUMS does not list itself
	tries := 5
	if len(listLiveUpdateTunnels("")) > 0 {
		tries = 2
	}
	dlErr := spin("Downloading release files for linux/"+arch, func() error {
		for _, f := range append([]string{"SHA256SUMS", "SHA256SUMS.sig"}, listed...) {
			if err := downloadTries(filepath.Join(sub, f), base+"/"+f, tries); err != nil {
				return err
			}
		}
		return nil
	})
	if dlErr != nil {
		var tdir, usedTun string
		var hadTuns bool
		var tErr error
		if len(listLiveUpdateTunnels("")) > 0 {
			_ = spin("Direct download failed; trying live tunnel fallback", func() error {
				tdir, usedTun, hadTuns, tErr = downloadVerifiedBundleViaTunnels(bdir, "", "", arch, "")
				return tErr
			})
		}
		if tErr == nil && tdir != "" {
			_ = os.RemoveAll(sub)
			if rerr := os.Rename(tdir, sub); rerr != nil {
				Err("Failed to prepare bundle directory: " + rerr.Error())
				return false
			}
			Ok("Downloaded and verified release files through live tunnel '" + usedTun + "'")
		} else {
			if hadTuns && tErr != nil {
				Warn("Tunnel download fallback failed: " + tErr.Error())
			}
			Err("Download failed from " + base + ".")
			return false
		}
	}
	sums, _ := os.ReadFile(filepath.Join(sub, "SHA256SUMS"))
	sig, _ := os.ReadFile(filepath.Join(sub, "SHA256SUMS.sig"))
	if !sumsVerify(sums, sig, "") {
		Err("Signature check on SHA256SUMS failed; refusing to create an unverified bundle.")
		return false
	}
	for _, f := range listed {
		if !sumsHas(sums, f, fileSHA(filepath.Join(sub, f))) {
			Err("Checksum mismatch for " + f + " in SHA256SUMS; aborting.")
			return false
		}
		_ = os.Chmod(filepath.Join(sub, f), 0o755)
	}
	if outB, err := exec.Command("tar", "-czf", out, "-C", bdir, "rift-offline-"+arch).CombinedOutput(); err != nil {
		Err("Failed to write archive '" + out + "': " + strings.TrimSpace(string(outB)))
		return false
	}
	Ok("Verified offline bundle written: " + BOLD + out + RST)
	Hint("1. Copy to the entry server:   scp \"" + out + "\" root@IRAN_IP:/root/")
	Hint("2. Fresh install:  tar xzf /root/" + filepath.Base(out) + " -C /root && bash /root/rift-offline-" + arch + "/install.sh")
	Hint("3. Offline update: rift update --from /root/" + filepath.Base(out))
	return true
}

// ---- uninstall ----

func kreplyConf() string { return "/etc/sysctl.d/90-" + P.Prefix + "-reverse.conf" }

func kreplyRestore() {
	if !fileExists(kreplyConf()) {
		return
	}
	_ = os.Remove(kreplyConf())
	orig := filepath.Join(P.Conf, ".kreply.orig")
	if fileExists(orig) && exec.Command("sysctl", "-q", "-p", orig).Run() == nil {
		_ = os.Remove(orig)
	}
	Ok("Restored the kernel's normal ping replies (no ICMP tunnel that needs it is left).")
}

func listUnits(patterns ...string) []string {
	out, _ := exec.Command("systemctl", append([]string{"list-units", "--all", "--plain", "--no-legend"}, patterns...)...).Output()
	var us []string
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			us = append(us, f[0])
		}
	}
	return us
}

func uninstallAll() bool {
	list := TunnelsAll()
	fmt.Fprintln(Stdout)
	if len(list) > 0 {
		Warn("These tunnels will be stopped:")
		shown := listedTunnels() // helpers (NAME-r, NAME-e-*) go with their tunnel; listing them buried it in ~50 lines
		for _, n := range shown {
			fmt.Fprintf(Stdout, "      %s%-14s%s %s · %s\n", BOLD, n, RST, RoleLabel(Role(n)), Cfg(n, "carrier"))
		}
		if k := len(list) - len(shown); k > 0 {
			Hint(fmt.Sprintf("and %d helper tunnel(s) that belong to them", k))
		}
	} else {
		Hint("No tunnels are configured.")
	}
	fmt.Fprintln(Stdout)
	ans := "uninstall"
	if !NonInteractive {
		ans = Ask("Type 'uninstall' to remove Rift (empty = cancel)", "")
	}
	if ans != "uninstall" {
		Warn("Cancelled.")
		return false
	}
	oldOut, oldErr := Stdout, Stderr
	Stdout, Stderr = io.Discard, io.Discard
	healDisable()
	Stdout, Stderr = oldOut, oldErr
	units := map[string]bool{}
	for _, u := range listUnits(P.Prefix + "@*") {
		units[u] = true
	}
	for _, n := range list {
		units[Unit(n)+".service"] = true
	}
	for u := range units {
		_ = Systemctl("disable", "--now", u)
	}
	for _, n := range list {
		if !isAutoExt(n) {
			continue
		}
		if f := extFWSpec(Cfg(n, "carrier"), lastColon(Cfg(n, "listen"))); f != "" {
			fwClose(f)
		}
	}
	kreplyRestore()
	ud := unitDir()
	if fileExists(panelConf()) || fileExists(filepath.Join(ud, panelUnit()+".service")) {
		oldOut, oldErr := Stdout, Stderr
		Stdout, Stderr = io.Discard, io.Discard
		panelDisable(false) // the unit and its port; panel.conf goes with $CONF below if the owner says so
		Stdout, Stderr = oldOut, oldErr
		_ = os.RemoveAll(panelDataDir())
	}
	for _, pat := range []string{"-bondretest-*.service", "-bondretest-*.timer"} {
		fs, _ := filepath.Glob(filepath.Join(ud, P.Prefix+pat))
		for _, f := range fs {
			_ = systemctlOK("disable", "--now", filepath.Base(f))
			_ = os.Remove(f)
		}
	}
	for _, u := range listUnits(P.Prefix+"-autowatch-*", P.Prefix+"-autoretest-*", P.Prefix+"-matrix-*") {
		_ = Systemctl("stop", u)
		_ = Systemctl("reset-failed", u)
	}
	for _, n := range list {
		for _, f := range stateFiles(n) {
			_ = os.Remove(f)
		}
	}
	autoOptBase := P.Prefix + "-auto-optimize"
	if fileExists(filepath.Join(ud, autoOptBase+".timer")) {
		_ = systemctlOK("disable", "--now", autoOptBase+".timer")
	}
	if P.DaemonUnit != "" && fileExists(filepath.Join(ud, P.DaemonUnit)) {
		_ = systemctlOK("disable", "--now", P.DaemonUnit)
	}
	rprobeBin := envOr("RIFT_RPROBE_BIN", "")
	if rprobeBin == "" && P.Bin != "" {
		rprobeBin = filepath.Join(filepath.Dir(P.Bin), "rprobe")
	}
	rmList := []string{
		filepath.Join(ud, P.Prefix+"@.service"),
		filepath.Join(ud, autoOptBase+".service"),
		filepath.Join(ud, autoOptBase+".timer"),
		P.Bin, P.Bin + ".prev", P.Bin + ".bak", P.Bin + ".new",
		P.EngineBin, P.EngineBin + ".prev", P.EngineBin + ".bak", P.EngineBin + ".new",
	}
	if P.DaemonUnit != "" {
		rmList = append(rmList, filepath.Join(ud, P.DaemonUnit))
	}
	if rprobeBin != "" {
		rmList = append(rmList, rprobeBin, rprobeBin+".prev", rprobeBin+".bak", rprobeBin+".new")
	}
	for _, f := range rmList {
		if f != "" {
			_ = os.Remove(f)
		}
	}
	optDir := "/opt/" + P.Prefix
	if P.Sandbox {
		_ = os.RemoveAll(P.Run)
		_ = os.RemoveAll(envOr("RIFT_AUTO_RUN", "/run/"+P.Prefix+"-auto"))
		if filepath.Dir(P.Bin) == optDir {
			_ = os.RemoveAll(optDir)
			Ok("Removed " + optDir)
		}
	}
	_ = Systemctl("daemon-reload")
	Ok("Services and binaries removed.")
	if fileExists(P.Conf) && Confirm("Also delete "+P.Conf+" (tunnel configs, keys, tokens)?", P.Sandbox || NonInteractive) {
		_ = os.RemoveAll(P.Conf)
		Ok("Configuration deleted.")
	}
	Ok("Rift removed.")
	if P.Sandbox {
		if filepath.Dir(P.Mgr) == optDir {
			_ = os.RemoveAll(optDir)
			Ok("Removed " + optDir + " (including the manager)")
		} else {
			Hint("Sandbox: the manager (" + P.Mgr + ") was left in place; delete it by hand if you copied it.")
		}
	} else {
		_ = os.Remove(P.Mgr)
		_ = os.Remove("/usr/local/bin/rift-manager")
	}
	return true
}

// ---- auto-heal (run every minute by the heal timer; plain text, no colour) ----

func readInt(p string) int {
	b, _ := os.ReadFile(p)
	return atoi(strings.TrimSpace(string(b)))
}

func writeInt(p string, v int) { _ = os.WriteFile(p, []byte(strconv.Itoa(v)+"\n"), 0o644) }

func rmAll(ps ...string) {
	for _, p := range ps {
		_ = os.Remove(p)
	}
}

// recent: p was touched within d.
func recent(p string, d time.Duration) bool {
	fi, err := os.Stat(p)
	return err == nil && time.Since(fi.ModTime()) < d
}

// runEnvArgs are the --setenv arguments a transient heal unit needs.
func runEnvArgs() []string {
	a := []string{"--setenv=RIFT_CONF=" + P.Conf, "--setenv=RIFT_RUN=" + P.Run, "--setenv=RIFT_PREFIX=" + P.Prefix}
	if os.Getenv("RIFT_BIN") != "" || P.Sandbox {
		a = append(a, "--setenv=RIFT_BIN="+P.Bin)
	}
	if os.Getenv("RIFT_ENGINE_BIN") != "" || P.Sandbox {
		a = append(a, "--setenv=RIFT_ENGINE_BIN="+engineBin())
	}
	for _, k := range []string{"RIFT_AUTO_RUN"} {
		if v := os.Getenv(k); v != "" {
			a = append(a, "--setenv="+k+"="+v)
		}
	}
	return a
}

// healSpawn runs the manager with args in a transient unit at most once per
// every window, so the work outlives this heal pass.
func healSpawn(stamp string, every time.Duration, unit string, extra []string, args ...string) {
	if recent(stamp, every) {
		return
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return
	}
	_ = os.WriteFile(stamp, nil, 0o644)
	a := append([]string{"--quiet", "--collect", "--unit", unit}, runEnvArgs()...)
	a = append(append(a, extra...), P.Mgr)
	_ = exec.Command("systemd-run", append(a, args...)...).Run()
}

func healRetest(n string) {
	envLogger("rift-heal", "tunnel "+n+" still down after restarts, testing the other connection types")
	healSpawn(filepath.Join(P.Run, n+".retest"), 30*time.Minute, P.Prefix+"-autoretest-"+n, nil, "auto-retest", n, "--yes")
}

func healMatrix(n string) {
	envLogger("rift-heal", "tunnel "+n+" still down after 3 restart cycles, running the anti-censor matrix")
	healSpawn(filepath.Join(P.Run, n+".matrix"), time.Hour, P.Prefix+"-matrix-"+n, []string{"--setenv=AC_FALLBACK=1"}, "matrix", n, "--yes")
}

func cdnTunnelP(n string) bool {
	return Role(n) == "Iran" && !IsReverse(n) && isCDNCarrier(Cfg(n, "carrier")) && Cfg(n, "sni")+Cfg(n, "host") != ""
}

func healAutoHelpers(parent string) {
	healAutoHelpersSnap(parent, nil)
}

func healAutoHelpersSnap(parent string, snap map[string]UnitState) {
	if !IsAutoKharej(parent) {
		return
	}
	trimmed := AutoIsTrimmed(parent)
	unitActive := func(u string) bool {
		if snap != nil {
			if st, ok := snap[Unit(u)]; ok {
				return st.Active
			}
		}
		return IsActive(Unit(u))
	}
	unitEnabled := func(u string) bool {
		if snap != nil {
			if st, ok := snap[Unit(u)]; ok {
				return st.Enabled
			}
		}
		return IsEnabled(Unit(u))
	}
	if !trimmed && (!unitEnabled(parent) || !unitActive(parent)) {
		return
	}
	for _, u := range autoHelpers(parent) {
		if trimmed {
			if !unitEnabled(u) {
				continue
			}
		} else if !unitEnabled(u) {
			_ = Systemctl("enable", Unit(u))
		}
		if !unitActive(u) {
			envLogger("rift-heal", "auto helper "+u+" is down, restarting")
			_ = Systemctl("restart", Unit(u))
		}
	}
}

// slaFile reads the key=value SLA limits of a tunnel.
func slaVal(f, key string) int {
	b, _ := os.ReadFile(f)
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			return atoi(strings.TrimSpace(v))
		}
	}
	return 0
}

// heal restarts Iran tunnels that stay down 3 checks in a row, tracks SLA
// breaches, escalates to a retest or the matrix, and keeps auto Kharej helpers
// running.
func heal() {
	_ = os.MkdirAll(P.Run, 0o755)
	healPanel()
	managed := ManagedTunnels()
	var unitNames []string
	seenUnit := map[string]bool{}
	addUnit := func(n string) {
		u := Unit(n)
		if !seenUnit[u] {
			seenUnit[u] = true
			unitNames = append(unitNames, u)
		}
	}
	for _, n := range managed {
		addUnit(n)
		if Role(n) == "Kharej" && IsAutoKharej(n) {
			for _, hu := range autoHelpers(n) {
				addUnit(hu)
			}
		}
	}
	snap := UnitStates(unitNames)
	hasSnap := len(snap) > 0
	snapActive := func(n string) bool {
		if hasSnap {
			if st, ok := snap[Unit(n)]; ok {
				return st.Active
			}
		}
		return IsActive(Unit(n))
	}
	snapEnabled := func(n string) bool {
		if hasSnap {
			if st, ok := snap[Unit(n)]; ok {
				return st.Enabled
			}
		}
		return IsEnabled(Unit(n))
	}
	for _, n := range managed {
		if Role(n) != "Iran" || !snapEnabled(n) {
			continue
		}
		f := filepath.Join(P.Run, n+".down")
		cyc := filepath.Join(P.Run, n+".cycles")
		bf := filepath.Join(P.Run, n+".sla_breach")
		sb := filepath.Join(P.Run, n+".sla_bytes")
		snapInactive := func(n string) bool {
			if hasSnap {
				if st, ok := snap[Unit(n)]; ok {
					return st.State == "inactive"
				}
			}
			return ShowProp(Unit(n), "ActiveState") == "inactive"
		}
		// no metrics: nothing to judge by, never count it as down
		if Cfg(n, "metrics") == "" || !snapActive(n) && snapInactive(n) {
			rmAll(f, cyc, bf, sb)
			continue
		}
		m, _ := p1Stats(n)
		age := -1.0
		if m != nil && get(m, "last_rx_age_ms") != "" {
			age = getF(m, "last_rx_age_ms")
		}
		if m != nil && get(m, "alive") == "true" && age >= 0 && age < 35000 {
			rmAll(f, cyc)
			healSLA(n, m, bf, sb)
			continue
		}
		cnt := readInt(f) + 1
		writeInt(f, cnt)
		if cnt < 3 {
			continue
		}
		envLogger("rift-heal", fmt.Sprintf("tunnel %s down for %d checks, restarting", n, cnt))
		_ = Systemctl("restart", Unit(n))
		_ = os.Remove(f)
		c := readInt(cyc) + 1
		writeInt(cyc, c)
		cr := Cfg(n, "carrier")
		if c >= 2 && !IsReverse(n) && IsPoolList(cr) && Cfg(n, "fake-sni") == "" {
			envLogger("rift-heal", "tunnel "+n+": restarts do not fix it and it runs with no anti-censor; if the route is being filtered, run: rift blackout "+n+" <allowlisted-name>")
		}
		if _, v6 := ip6Pair(n); v6 != "" && c >= 2 && !IsReverse(n) && !recent(filepath.Join(P.Run, n+".ip6try"), 30*time.Minute) {
			envLogger("rift-heal", "tunnel "+n+" still down after restarts, trying IPv4 instead of IPv6")
			healSpawn(filepath.Join(P.Run, n+".ip6try"), 30*time.Minute, P.Prefix+"-ip6-"+n, nil, "ipv6", n, "fallback", "--yes")
			continue
		}
		if c >= 3 && !IsReverse(n) && (IsPool(cr) || cr == "icmp") {
			healMatrix(n)
		}
		if c >= 2 && (fileExists(filepath.Join(P.Conf, n+".auto")) || BinVerOK("2.2.0") && cdnTunnelP(n)) {
			healRetest(n)
		}
	}
	// the slow half (migration, the Iran-IP sync over every helper's /stats) every 5 minutes, as the bash heal does;
	// a tunnel made in the last 10 minutes without its companion is synced every pass
	stamp := filepath.Join(P.Run, "heal.slow")
	st, err := os.Stat(stamp)
	slow := err != nil || time.Since(st.ModTime()) > 4*time.Minute
	if slow {
		_ = os.WriteFile(stamp, nil, 0o644)
		_ = os.Chtimes(stamp, time.Now(), time.Now())
		autoMigrateAll(false)
		sweepAllExitTests()
	}
	healIPv6(slow)
	for _, u := range orphanHelpers() { // 4.1.2 / 4.6.3: a deleted or rolled-back auto tunnel left its helpers running
		parent := autoExtParent(u)
		if parent == "" {
			if p, ok := strings.CutSuffix(u, "-r"); ok {
				parent = p
			} else if i := strings.LastIndex(u, "-e-"); i > 0 {
				parent = u[:i]
			}
		}
		envLogger("rift-heal", "removing "+u+": its auto tunnel "+parent+" is gone")
		_ = Systemctl("disable", "--now", Unit(u))
		autoDropUnit(u)
	}
	pruneOrphanStateFiles()
	for _, n := range cleanOrphanUnits() {
		envLogger("rift-heal", "disabled orphan unit without config: "+n)
	}
	for _, n := range managed {
		if Role(n) == "Kharej" && IsAutoKharej(n) {
			if yml, err := os.Stat(filepath.Join(P.Conf, n+".yml")); slow ||
				!fileExists(filepath.Join(P.Conf, n+"-r.yml")) && err == nil && time.Since(yml.ModTime()) < 10*time.Minute {
				autoSyncCompanion(n)
			}
			var s map[string]UnitState
			if hasSnap {
				s = snap
			}
			healAutoHelpersSnap(n, s)
		}
	}
}

// orphanHelpers are hidden auto helpers (NAME-e-SHAPE or NAME-r) whose parent config is gone (4.1.2 / 4.6.3).
func orphanHelpers() []string {
	var out []string
	seen := map[string]bool{}
	add := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	ms, _ := filepath.Glob(filepath.Join(P.Conf, "*-e-*.autoext"))
	for _, m := range ms {
		u := strings.TrimSuffix(filepath.Base(m), ".autoext")
		if p := autoExtParent(u); p != "" && !fileExists(filepath.Join(P.Conf, p+".yml")) {
			add(u)
		}
	}
	// Also catch orphaned NAME-r companions and NAME-e-* helpers whose .autoext was lost: require missing parent
	// .yml AND key-file pointing to that missing parent's .key so standalone tunnels are never touched.
	for _, pat := range []string{"*-r.yml", "*-e-*.yml"} {
		ys, _ := filepath.Glob(filepath.Join(P.Conf, pat))
		for _, y := range ys {
			u := strings.TrimSuffix(filepath.Base(y), ".yml")
			if seen[u] {
				continue
			}
			var base string
			if strings.HasSuffix(u, "-r") {
				base = strings.TrimSuffix(u, "-r")
			} else if i := strings.LastIndex(u, "-e-"); i > 0 {
				base = u[:i]
			}
			if base == "" || fileExists(filepath.Join(P.Conf, base+".yml")) {
				continue
			}
			parentKey := filepath.Join(P.Conf, base+".key")
			if Cfg(u, "key-file") == parentKey && !fileExists(parentKey) {
				add(u)
			}
		}
	}
	return out
}

// pruneOrphanStateFiles removes leftover .yml.pn / .yml.quota.json / .yml.totals.json files whose tunnel .yml
// no longer exists (4.6.3).
func pruneOrphanStateFiles() {
	for _, suf := range []string{".yml.pn", ".yml.quota.json", ".yml.totals.json", ".yml.totals.json.host"} {
		files, _ := filepath.Glob(filepath.Join(P.Conf, "*"+suf))
		for _, f := range files {
			n := strings.TrimSuffix(filepath.Base(f), suf)
			if n != "" && !fileExists(filepath.Join(P.Conf, n+".yml")) {
				_ = os.Remove(f)
			}
		}
	}
}

// healPanel restarts the web panel only when it is on (panel.conf exists) and its unit failed (plan D4): it never
// starts a panel the owner turned off.
func healPanel() {
	if fileExists(panelConf()) && systemctlOK("is-failed", "-q", panelUnit()) {
		envLogger("rift-heal", "web panel failed, restarting")
		_ = Systemctl("restart", panelUnit())
	}
}

// healSLA counts consecutive SLA breaches of a live tunnel (rtt, loss, or the
// measured rate while streams are open) and retests an auto tunnel after 3.
func healSLA(n string, m map[string]any, bf, sb string) {
	sf := filepath.Join(P.Conf, n+".sla")
	if !fileExists(sf) {
		return
	}
	minR, maxRTT, maxLoss := slaVal(sf, "sla_min_rate_kbps"), slaVal(sf, "sla_max_rtt_ms"), slaVal(sf, "sla_max_loss_pct")
	rtt := getF(m, "rtt_ms")
	if rtt == 0 {
		rtt = getF(m, "srtt_ms")
	}
	loss := getF(m, "loss_pct")
	tot := getF(m, "bytes_in_total") + getF(m, "bytes_out_total")
	now := time.Now().Unix()
	rate := -1
	if b, err := os.ReadFile(sb); err == nil {
		var pt float64
		var pn int64
		if _, err := fmt.Sscan(string(b), &pt, &pn); err == nil && tot >= pt && now > pn {
			rate = int((tot - pt) * 8 / 1000 / float64(now-pn))
		}
	}
	_ = os.WriteFile(sb, []byte(fmt.Sprintf("%.0f %d\n", tot, now)), 0o644)
	act := getIFlat(m, "streams_total", "streams")
	breached := maxRTT > 0 && int(rtt) > maxRTT || maxLoss > 0 && int(loss) > maxLoss ||
		minR > 0 && rate >= 0 && act > 0 && rate < minR
	if !breached {
		_ = os.Remove(bf)
		return
	}
	c := readInt(bf) + 1
	writeInt(bf, c)
	if c < 3 {
		return
	}
	envLogger("rift-heal", fmt.Sprintf("tunnel %s breached SLA for 3 consecutive checks (rtt=%.1fms, loss=%.1f%%, rate=%dkbps), triggering re-evaluation", n, rtt, loss, rate))
	_ = os.Remove(bf)
	_ = os.WriteFile(filepath.Join(P.Run, n+".sla_triggered"), nil, 0o644)
	if fileExists(filepath.Join(P.Conf, n+".auto")) {
		healRetest(n)
	}
}
