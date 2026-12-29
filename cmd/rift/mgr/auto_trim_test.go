package mgr

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func setupTrimTestEnv(t *testing.T) (conf string, calls *[]string, fwClosed *[]string) {
	t.Helper()
	dir := t.TempDir()
	oldP, oldSys, oldFW := P, sysdRun, envFWClose
	var c, fwc []string
	P = Paths{
		Prefix: "rift",
		Conf:   dir,
		Run:    dir,
		MConf:  filepath.Join(dir, ".manager.conf"),
	}
	sysdRun = func(args ...string) error {
		c = append(c, strings.Join(args, " "))
		return nil
	}
	envFWClose = func(specs ...string) {
		fwc = append(fwc, specs...)
	}
	t.Cleanup(func() {
		P, sysdRun, envFWClose = oldP, oldSys, oldFW
	})
	return dir, &c, &fwc
}

func TestAutoTrimExplicitMixedDirectAndRevBond(t *testing.T) {
	conf, _, fwClosed := setupTrimTestEnv(t)
	plan := "d=udp:24486,tcp:23456,tls:22901,vision:19385,stealth:31822;r=udp:26111,tcp:14678,vision:16269"
	tok := MakeToken("auto", "203.0.113.10", "secret", "/api/x", "", "", "443", "", plan)
	os.WriteFile(filepath.Join(conf, "test.token"), []byte(tok+"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "test.yml"), []byte(strings.Join([]string{
		"mode: server",
		"peer-vision-rev: 198.51.100.10:27841",
		"carrier: icmp+udp+tcp+tls+vision+stealth+vision-rev+stealth-rev",
		`listen-udp: ":24486"`,
		`listen-tcp: ":23456"`,
		`listen-tls: ":22901"`,
		`listen-vision: ":19385"`,
		`listen-stealth: ":31822"`,
		"peer-stealth-rev: 198.51.100.10:18342",
		"ports:",
		`  - "443"`,
		"",
	}, "\n")), 0o600)
	os.WriteFile(filepath.Join(conf, "test-r.yml"), []byte("mode: server\ncarrier: icmp+udp+tcp\nreverse: true\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "test-e-vxlan.yml"), []byte("mode: server\ncarrier: vxlan\nlisten: \":30116\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "test-e-vxlan.autoext"), []byte("test\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "test-e-ptcp.yml"), []byte("mode: server\ncarrier: ptcp\nlisten: \":27713\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "test-e-ptcp.autoext"), []byte("test\n"), 0o600)

	res, err := AutoTrimExplicit("test", []string{"vision", "vision-rev", "stealth-rev"}, nil, nil, false)
	if err != nil {
		t.Fatalf("AutoTrimExplicit: %v", err)
	}
	if !AutoIsTrimmed("test") {
		t.Fatal("expected test.trimmed marker")
	}
	yml := mustRead(filepath.Join(conf, "test.yml"))
	for _, want := range []string{
		"carrier: vision+vision-rev+stealth-rev",
		`listen-vision: ":19385"`,
		"peer-vision-rev: 198.51.100.10:27841",
		"peer-stealth-rev: 198.51.100.10:18342",
	} {
		if !strings.Contains(yml, want) {
			t.Errorf("trimmed test.yml missing %q:\n%s", want, yml)
		}
	}
	for _, bad := range []string{"listen-udp:", "listen-tcp:", "listen-tls:", "listen-stealth:"} {
		if strings.Contains(yml, bad) {
			t.Errorf("trimmed test.yml kept unused %q:\n%s", bad, yml)
		}
	}
	for _, gone := range []string{"test-r.yml", "test-e-vxlan.yml", "test-e-vxlan.autoext", "test-e-ptcp.yml", "test-e-ptcp.autoext"} {
		if fileExists(filepath.Join(conf, gone)) {
			t.Errorf("expected helper file %s to be removed", gone)
		}
	}
	for _, port := range []string{"24486/udp", "23456/tcp", "22901/tcp", "31822/tcp", "30116/udp", "27713/tcp"} {
		if !slices.Contains(*fwClosed, port) {
			t.Errorf("expected firewall close for %s; got %v", port, *fwClosed)
		}
	}
	if len(res.Dropped) != 3 {
		t.Errorf("dropped = %v, want 3 (test-e-ptcp, test-e-vxlan, test-r)", res.Dropped)
	}
}

func TestAutoTrimExplicitPureReverseAndExtOnly(t *testing.T) {
	conf, calls, _ := setupTrimTestEnv(t)
	plan := "d=udp:24486,tcp:23456;r=udp:26111,tcp:14678,vision:16269"
	tok := MakeToken("auto", "203.0.113.10", "secret", "/api/x", "", "", "443", "", plan)
	os.WriteFile(filepath.Join(conf, "rv.token"), []byte(tok+"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "rv.yml"), []byte("mode: server\ncarrier: icmp+udp+tcp\nlisten-udp: \":24486\"\nlisten-tcp: \":23456\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "rv-r.yml"), []byte("mode: server\ncarrier: icmp+udp+tcp+vision\nreverse: true\npeer-icmp: 198.51.100.10\npeer-udp: 198.51.100.10:26111\npeer-tcp: 198.51.100.10:14678\npeer-vision: 198.51.100.10:16269\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "rv-e-vxlan.yml"), []byte("mode: server\ncarrier: vxlan\nlisten: \":30116\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "rv-e-vxlan.autoext"), []byte("rv\n"), 0o600)

	if _, err := AutoTrimExplicit("rv", nil, []string{"vision"}, nil, false); err != nil {
		t.Fatalf("pure reverse trim: %v", err)
	}
	ryml := mustRead(filepath.Join(conf, "rv-r.yml"))
	if !strings.Contains(ryml, "carrier: vision\n") || !strings.Contains(ryml, "peer-vision: 198.51.100.10:16269") {
		t.Errorf("rv-r.yml unexpected:\n%s", ryml)
	}
	if strings.Contains(ryml, "peer-tcp:") || strings.Contains(ryml, "peer-udp:") {
		t.Errorf("rv-r.yml kept unused reverse peers:\n%s", ryml)
	}
	if fileExists(filepath.Join(conf, "rv-e-vxlan.yml")) {
		t.Error("expected rv-e-vxlan removed")
	}
	if !slices.Contains(*calls, "stop "+Unit("rv")) || !slices.Contains(*calls, "disable "+Unit("rv")) {
		t.Errorf("expected idle parent rv stopped+disabled; calls=%v", *calls)
	}
	if !fileExists(filepath.Join(conf, "rv.yml")) {
		t.Error("parent rv.yml must be preserved for reopen")
	}

	// ext-only keeps only the requested helper and stops parent & -r.
	os.WriteFile(filepath.Join(conf, "ex.token"), []byte(tok+"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "ex.yml"), []byte("mode: server\ncarrier: icmp+udp+tcp\nlisten-udp: \":24486\"\nlisten-tcp: \":23456\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "ex-e-vxlan.yml"), []byte("mode: server\ncarrier: vxlan\nlisten: \":30116\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "ex-e-vxlan.autoext"), []byte("ex\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "ex-e-ptcp.yml"), []byte("mode: server\ncarrier: ptcp\nlisten: \":27713\"\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "ex-e-ptcp.autoext"), []byte("ex\n"), 0o600)
	if _, err := AutoTrimExplicit("ex", nil, nil, []string{"vxlan"}, false); err != nil {
		t.Fatalf("ext-only trim: %v", err)
	}
	if !fileExists(filepath.Join(conf, "ex-e-vxlan.yml")) {
		t.Error("expected ex-e-vxlan kept")
	}
	if fileExists(filepath.Join(conf, "ex-e-ptcp.yml")) {
		t.Error("expected ex-e-ptcp dropped")
	}
}

func TestAutoTrimRefusesLink(t *testing.T) {
	conf, _, _ := setupTrimTestEnv(t)
	os.WriteFile(filepath.Join(conf, "pair.yml"), []byte("mode: server\ncarrier: icmp+udp\n"), 0o600)
	os.WriteFile(filepath.Join(conf, "pair.link"), []byte("kharej\n"), 0o600)
	if _, err := AutoTrimExplicit("pair", []string{"icmp"}, nil, nil, false); err == nil {
		t.Fatal("expected AutoTrimExplicit to refuse trimming hidden pairing link")
	}
	if AutoIsTrimmed("pair") {
		t.Fatal("pairing link must never get .trimmed")
	}
}

func TestKharejTrimSpecFromLocal(t *testing.T) {
	conf, _, _ := setupTrimTestEnv(t)
	cases := []struct {
		name           string
		yml            string
		d, r, e        string
		wantKeepParent bool
	}{
		{"single direct", "mode: client\ncarrier: vision\n", "vision", "", "", false},
		{"direct bond", "mode: client\ncarrier: tcp+udp+tls\n", "tcp,udp,tls", "", "", false},
		{"mixed direct+rev", "mode: client\ncarrier: vision+vision-rev+stealth-rev\n", "vision,vision-rev,stealth-rev", "", "", false},
		{"pure reverse bond", "mode: client\nreverse: true\ncarrier: vision+stealth\n", "", "vision,stealth", "", false},
		{"ext only", "mode: client\ncarrier: vxlan\n", "", "", "vxlan", false},
		{"shaped split bond", "mode: client\ncarrier: vxlan+tcp\n", "", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			os.WriteFile(filepath.Join(conf, "t.yml"), []byte(tc.yml), 0o600)
			d, r, e, kp := kharejTrimSpecFromLocal("t")
			if strings.Join(d, ",") != tc.d || strings.Join(r, ",") != tc.r || strings.Join(e, ",") != tc.e || kp != tc.wantKeepParent {
				t.Fatalf("got d=%v r=%v e=%v kp=%v, want d=%q r=%q e=%q kp=%v", d, r, e, kp, tc.d, tc.r, tc.e, tc.wantKeepParent)
			}
		})
	}
}

func TestAutoSavedRowsDeduplicatesRefined(t *testing.T) {
	conf, _, _ := setupTrimTestEnv(t)
	if at, preset, byLabel, rows := autoSavedRows("missing"); at != 0 || preset != "" || len(byLabel) != 0 || len(rows) != 0 {
		t.Fatalf("expected empty result for missing .atres, got at=%d preset=%q len=%d", at, preset, len(byLabel))
	}
	content := strings.Join([]string{
		"t=1798549011 preset=custom",
		"ok|vision|15.8|15.5|97",
		"ok|stealth reverse|16.3|14.5|101",
		"fail|grpc|timeout",
		"ok|vision|27.0|27.1|92",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(conf, "demo.atres"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	at, preset, byLabel, rows := autoSavedRows("demo")
	if at != 1798549011 || preset != "custom" {
		t.Fatalf("got header at=%d preset=%q", at, preset)
	}
	if len(rows) != 4 || len(byLabel) != 3 {
		t.Fatalf("got rows=%d dedup=%d, want 4/3", len(rows), len(byLabel))
	}
	if v := byLabel["vision"]; !v.OK || v.Down != 27.0 || v.Up != 27.1 || v.RTT != 92 {
		t.Fatalf("expected refined vision row 27.0/27.1/92, got %+v", v)
	}
	if f := byLabel["grpc"]; f.OK || f.Why != "timeout" {
		t.Fatalf("expected failed grpc row, got %+v", f)
	}
}
