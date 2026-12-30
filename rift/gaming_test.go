package rift

import (
	"testing"
)

func TestGamingDatagramDropOldestAndCap(t *testing.T) {
	cli, srv, _, _ := newPair(t, 0, 0, 0, Config{Gaming: true})
	defer cli.Close()
	defer srv.Close()

	if !cli.cfg.NoShape {
		t.Fatal("expected Gaming mode to force NoShape=true")
	}
	if w := cli.coalesceWindow(); w != 0 {
		t.Fatalf("expected Gaming coalesceWindow=0, got %v", w)
	}

	cli.mu.Lock()
	// Prevent immediate drain while checking queue eviction semantics.
	for i := 0; i < 80; i++ {
		p := []byte{byte(i)}
		f := getPkt(len(p) + 24)[:0]
		f = append(f, frDgram)
		f = appendUv(f, 1)
		f = appendUv(f, 7777)
		f = appendUv(f, uint64(len(p)))
		f = append(f, p...)
		for len(cli.dq) > 0 && (len(cli.dq)+1 > dgramGamingQueueMax || cli.dqBytes+len(f) > dgramGamingQueueBytes) {
			cli.evictOldestDgram()
		}
		cli.dq = append(cli.dq, f)
		cli.dqBytes += len(f)
	}
	gotLen := len(cli.dq)
	dropped := cli.stats.DgramDropQueue
	firstPayload := cli.dq[0][len(cli.dq[0])-1]
	lastPayload := cli.dq[len(cli.dq)-1][len(cli.dq[len(cli.dq)-1])-1]
	cli.dropDgrams()
	cli.mu.Unlock()

	if gotLen != dgramGamingQueueMax {
		t.Fatalf("queue len = %d, want %d", gotLen, dgramGamingQueueMax)
	}
	if dropped != 80-dgramGamingQueueMax {
		t.Fatalf("dropped = %d, want %d", dropped, 80-dgramGamingQueueMax)
	}
	wantFirst := byte(80 - dgramGamingQueueMax)
	if firstPayload != wantFirst || lastPayload != 79 {
		t.Fatalf("expected newest datagrams %d..79, got %d..%d", wantFirst, firstPayload, lastPayload)
	}
}

func TestGamingDatagramPriorityOverSharedBulk(t *testing.T) {
	mk := func(gaming bool) int {
		cli, srv, _, _ := newPair(t, 0, 0, 0, Config{Gaming: gaming})
		defer cli.Close()
		defer srv.Close()
		cli.mu.Lock()
		defer cli.mu.Unlock()
		payload := make([]byte, 120)
		for i := 0; i < 6; i++ {
			f := getPkt(len(payload) + 24)[:0]
			f = append(f, frDgram)
			f = appendUv(f, uint64(i+1))
			f = appendUv(f, 7777)
			f = appendUv(f, uint64(len(payload)))
			f = append(f, payload...)
			cli.dq = append(cli.dq, f)
			cli.dqBytes += len(f)
		}
		out := cli.takeDgrams(nil, 600, 600, true)
		sent := int(cli.stats.DgramSent)
		cli.dropDgrams()
		_ = out
		return sent
	}

	normalSent := mk(false)
	gamingSent := mk(true)
	if gamingSent <= normalSent {
		t.Fatalf("expected gaming shared takeDgrams (%d) to beat normal half-room cap (%d)", gamingSent, normalSent)
	}
}
