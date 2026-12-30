package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kariztun/rift/cmd/rift/mgr"
)

func TestParseTrimmedCarrier(t *testing.T) {
	cases := []struct {
		in  string
		car string
		rev bool
	}{
		{"gue-ipip\n", "gue-ipip", false},
		{"r:gre", "gre", true},
		{"r:icmp r:gre", "icmp+gre", true},
		{"icmp r:gre", "icmp+gre", false},
		{"", "", false},
	}
	for _, tc := range cases {
		car, rev := parseTrimmedCarrier(tc.in)
		if car != tc.car || rev != tc.rev {
			t.Errorf("parseTrimmedCarrier(%q) = (%q, %v), want (%q, %v)", tc.in, car, rev, tc.car, tc.rev)
		}
	}
}

func TestEffectiveFamilyTunnel(t *testing.T) {
	cfgs := map[string]map[string]string{
		"game":            {"carrier": "icmp+udp+tcp+tls+gre+ipip"},
		"game-e-gue-ipip": {"carrier": "gue-ipip"},
		"game-r":          {"carrier": "gre"},
	}
	cfgOf := func(u, k string) string { return cfgs[u][k] }
	isRevOf := func(u string) bool { return u == "game-r" }
	unitKey := func(u string) string { return "rift@" + u }

	// Case 1: parent stopped, shape helper active -> Up, carrier is gue-ipip.
	st1 := map[string]mgr.UnitState{
		"rift@game":            {Active: false, Enabled: false},
		"rift@game-e-gue-ipip": {Active: true, Enabled: true, Uptime: "5m", Restarts: 2},
	}
	act, en, up, rs, car, rev := effectiveFamilyTunnel(
		"game", []string{"game", "game-e-gue-ipip"}, st1,
		true, true, "gue-ipip", cfgOf, isRevOf, unitKey,
	)
	if !act || !en || up != "5m" || rs != 2 || car != "gue-ipip" || rev {
		t.Fatalf("case 1 got (%v,%v,%q,%d,%q,%v)", act, en, up, rs, car, rev)
	}

	// Case 2: parent stopped, reverse companion active -> Up, carrier gre, reverse true.
	st2 := map[string]mgr.UnitState{
		"rift@game":   {Active: false, Enabled: false},
		"rift@game-r": {Active: true, Enabled: true, Uptime: "2m"},
	}
	act, en, up, _, car, rev = effectiveFamilyTunnel(
		"game", []string{"game", "game-r"}, st2,
		true, true, "r:gre", cfgOf, isRevOf, unitKey,
	)
	if !act || !en || up != "2m" || car != "gre" || !rev {
		t.Fatalf("case 2 got (%v,%v,%q,%q,%v)", act, en, up, car, rev)
	}

	// Case 3: parent & helper both stopped, trimmed -> Stopped, carrier still gue-ipip (not stale 16-carrier list).
	st3 := map[string]mgr.UnitState{
		"rift@game":            {Active: false, Enabled: false},
		"rift@game-e-gue-ipip": {Active: false, Enabled: true},
	}
	act, en, _, _, car, rev = effectiveFamilyTunnel(
		"game", []string{"game", "game-e-gue-ipip"}, st3,
		true, true, "gue-ipip", cfgOf, isRevOf, unitKey,
	)
	if act || !en || car != "gue-ipip" || rev {
		t.Fatalf("case 3 got (%v,%v,%q,%v)", act, en, car, rev)
	}
}

func TestUnitSourceSiblingTrimmedStoppedFallback(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "pair.link"), []byte("1\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "game.yml"), []byte("mode: server\ncarrier: icmp+udp+tcp+gre+ipip\nmetrics: 127.0.0.1:19753\nports:\n  - 4444\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "game.trimmed"), []byte("gue-ipip\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "game-e-gue-ipip.autoext"), []byte("game\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "game-e-gue-ipip.yml"), []byte("mode: server\ncarrier: gue-ipip\nmetrics: 127.0.0.1:19756\n"), 0o600)

	u := &unitSource{name: "pair", dir: dir}
	helpers := u.siblingHelpers("game")
	if len(helpers) != 1 || helpers[0] != "game-e-gue-ipip" {
		t.Fatalf("siblingHelpers = %v, want [game-e-gue-ipip]", helpers)
	}
	// Use a fresh empty Supervisor so unitActive checks the supervisor (false for both units).
	sup := &Supervisor{tunnels: map[string]*managedTunnel{}}
	activeSup.Store(sup)
	defer activeSup.Store(nil)

	info, ok := u.sibling("game")
	if !ok {
		t.Fatal("expected sibling game to be visible")
	}
	if info.State != "inactive" || info.Carrier != "gue-ipip" {
		t.Fatalf("stopped trimmed sibling = %+v, want state=inactive carrier=gue-ipip", info)
	}

	// Simulate game-e-gue-ipip active in the supervisor -> sibling reports active, gue-ipip, and helper metrics.
	sup.tunnels["game-e-gue-ipip"] = &managedTunnel{name: "game-e-gue-ipip", state: "active"}
	info, ok = u.sibling("game")
	if !ok || info.State != "active" || info.Health != "ok" || info.Carrier != "gue-ipip" || info.Metrics != "127.0.0.1:19756" {
		t.Fatalf("active helper sibling = %+v", info)
	}
}
