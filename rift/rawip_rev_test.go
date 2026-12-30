//go:build linux

package rift

import "testing"

func TestRawIPReverseIdentSeparationAndEmptyKnock(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	gkD, inD, spD := rawIPIdent(key, false)
	gkR, inR, spR := rawIPIdent(key, true)
	if gkD == gkR {
		t.Fatalf("direct and reverse GRE keys collided: %x", gkD)
	}
	if inD == inR {
		t.Fatalf("direct and reverse inner IPv4 pairs collided: %v", inD)
	}
	if spD == spR {
		t.Fatalf("direct and reverse inner UDP ports collided: %v", spD)
	}
	r := &RawIPIO{gre: true, server: true, reverse: true, key: gkR, in: inR, sport: spR, hdrBytes: 36}
	knockFrame := r.frame(nil, nil)
	if got := r.unframe(knockFrame); got != nil {
		t.Fatalf("expected empty knock frame to be ignored by unframe, got %d bytes", len(got))
	}
}
