package main

// Go Wave 0 of the 2026-11-04 audit fix plan: M1/M15 (-mtu ceiling), D7 (shaped carriers are single-carrier) and M7
// (the quiet-idle stats line ignores noise-only traffic).

import (
	"testing"

	"github.com/kariztun/rift/rift"
)

func TestClampMaxPayload(t *testing.T) {
	for _, c := range []struct {
		name     string
		explicit int
		prof     rift.Profile
		want     int
		clamped  bool
	}{
		{"shaped udp ceiling", 1400, rift.Profile{MTU: 1326}, 1326, true},
		{"raw sit ceiling", 1400, rift.Profile{MTU: 1360}, 1360, true},
		{"gre ceiling", 1400, rift.Profile{MTU: 1364}, 1364, true},
		{"direct pool keeps its MaxMTU", 1 << 20, rift.Profile{MTU: 4096, MaxMTU: 16 << 10}, 16 << 10, true},
		{"under the ceiling", 1200, rift.Profile{MTU: 1326}, 1200, false},
		{"no profile (icmp) keeps -mtu", 1400, rift.Profile{}, 1400, false},
		{"unset -mtu", 0, rift.Profile{MTU: 1326}, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, clamped := clampMaxPayload(c.explicit, c.prof)
			if got != c.want || clamped != c.clamped {
				t.Fatalf("clampMaxPayload(%d, %+v) = %d, %v; want %d, %v", c.explicit, c.prof, got, clamped, c.want, c.clamped)
			}
		})
	}
}

// D7: the engine rejects a shaped carrier inside a '+' bond; the pure helper names the first offender.
func TestShapedBondCarrier(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"udp"}, ""},
		{[]string{"sit"}, ""}, // a single shaped carrier is not a bond
		{[]string{"vxlan"}, ""},
		{[]string{"icmp", "tcp", "tls"}, ""},
		{[]string{"tcp", "sit"}, ""},
		{[]string{"udp", "vxlan"}, ""},
		{[]string{"sit", "6to4"}, ""},
		{[]string{"tcp", "tls", "grpc", "dnscrypt-udp"}, ""},
		{[]string{"ptcp"}, ""},
		{[]string{"udp", "spray"}, "spray"},
		{[]string{"ptcp", "tcp"}, "ptcp"},
		{[]string{"tcp", "gre-tcp"}, "gre-tcp"},
		{[]string{"tcp", "ipip-tcp"}, "ipip-tcp"},
	} {
		if got := shapedBondCarrier(c.names); got != c.want {
			t.Errorf("shapedBondCarrier(%v) = %q, want %q", c.names, got, c.want)
		}
	}
	// In 5.1.0, F19 shaped carriers are bondable (asymmetric :up/:down); only hop & kernel-tunnel carriers stay solo.
	for _, n := range []string{"sit", "6to4", "xfrm-ipsec", "etherip", "l2tpv3",
		"fou-gre", "gue-ipip", "vxlan", "geneve", "dnscrypt-udp", "ntp-direct", "openvpn-dco", "srtp-direct"} {
		if shapedBondCarrier([]string{"tcp", n}) != "" {
			t.Errorf("%s should be allowed inside a bond in 5.1.0", n)
		}
	}
	// the hop carriers and new 5.1.0 transports must be in the -carrier table
	for _, n := range []string{"ptcp", "spray", "stealth", "sudoku", "xhttp", "vision", "chameleon"} {
		if !validCarrier[n] {
			t.Errorf("%s is not a valid -carrier", n)
		}
	}
}

// M7: noise-only traffic and keepalives must not keep the 10 s stats line alive; real traffic or a live stream must.
func TestQuietStats(t *testing.T) {
	base := rift.Stats{PktsIn: 10, PktsOut: 20, NoiseSent: 5}
	for _, c := range []struct {
		name     string
		st       rift.Stats
		sessions int
		quiet    bool
	}{
		{"nothing moved", base, 1, true},
		{"noise-only growth", rift.Stats{PktsIn: 10, PktsOut: 30, NoiseSent: 15}, 1, true},
		{"keepalives only", rift.Stats{PktsIn: 18, PktsOut: 28, NoiseSent: 5}, 1, true},
		{"input moved", rift.Stats{PktsIn: 51, PktsOut: 20, NoiseSent: 5}, 1, false},
		{"non-noise output moved", rift.Stats{PktsIn: 10, PktsOut: 61, NoiseSent: 5}, 1, false},
		{"keepalives of 4 sessions", rift.Stats{PktsIn: 90, PktsOut: 100, NoiseSent: 5}, 4, true},
		{"live stream", rift.Stats{PktsIn: 10, PktsOut: 20, NoiseSent: 5, Streams: 1}, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := quietStats(c.st, base, c.sessions); got != c.quiet {
				t.Fatalf("quietStats(%+v) = %v, want %v", c.st, got, c.quiet)
			}
		})
	}
}
