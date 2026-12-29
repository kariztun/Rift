// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package xhttp

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2/hpack"
)

func TestTokenishPaddingAndValidation(t *testing.T) {
	r := RangeConfig{From: 100, To: 1000}
	for range 50 {
		target := int(r.Rand())
		val := GeneratePadding(PaddingMethodTokenish, target)
		if val == "" {
			t.Fatal("empty padding")
		}
		huff := int(hpack.HuffmanEncodeLength(val))
		if huff < target-validationTolerance || huff > target+validationTolerance {
			t.Fatalf("huffman length %d out of tolerance for target %d", huff, target)
		}
		if !IsPaddingValid(val, r, PaddingMethodTokenish) {
			t.Fatalf("generated tokenish padding rejected (len=%d huff=%d)", len(val), huff)
		}
	}
	rep := GeneratePadding(PaddingMethodRepeatX, 250)
	if len(rep) != 250 || !IsPaddingValid(rep, r, PaddingMethodRepeatX) {
		t.Fatalf("repeat-x padding invalid: len=%d", len(rep))
	}
	if IsPaddingValid("too-short", r, "") {
		t.Fatal("short padding should be rejected")
	}

	req := httptest.NewRequest(http.MethodGet, "https://example.com/api/abc", nil)
	ApplyToRequest(req, PlacementConfig{Placement: PlacementQueryInHeader, Header: "Referer"}, PaddingMethodTokenish, 200)
	got, where := ExtractFromRequest(req)
	if where != PlacementQueryInHeader || !IsPaddingValid(got, r, PaddingMethodTokenish) {
		t.Fatalf("ExtractFromRequest got (%q, %q)", got, where)
	}
}

func TestUploadQueueReorderingAndReader(t *testing.T) {
	q := NewUploadQueue(16)
	defer q.Close()
	if err := q.Push(Packet{Seq: 2, Payload: []byte("WORLD")}); err != nil {
		t.Fatal(err)
	}
	if err := q.Push(Packet{Seq: 0, Payload: []byte("HELLO ")}); err != nil {
		t.Fatal(err)
	}
	if err := q.Push(Packet{Seq: 1, Payload: []byte("RIFT ")}); err != nil {
		t.Fatal(err)
	}
	// Duplicate old seq 0 must be ignored cleanly.
	if err := q.Push(Packet{Seq: 0, Payload: []byte("DUP")}); err != nil {
		t.Fatal(err)
	}
	// Partial reads across chunk boundaries.
	var out bytes.Buffer
	buf := make([]byte, 4)
	want := "HELLO RIFT WORLD"
	for out.Len() < len(want) {
		n, err := q.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(buf[:n])
	}
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}

	// Stream-up reader delegation.
	qs := NewUploadQueue(4)
	defer qs.Close()
	rc := io.NopCloser(bytes.NewReader([]byte("stream-data")))
	if err := qs.Push(Packet{Reader: rc}); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(qs)
	if err != nil || string(got) != "stream-data" {
		t.Fatalf("stream reader got %q err=%v", got, err)
	}
}

func TestUploadQueueOverflow(t *testing.T) {
	q := NewUploadQueue(2)
	defer q.Close()
	go func() {
		for seq := uint64(1); seq <= 3; seq++ {
			_ = q.Push(Packet{Seq: seq, Payload: []byte("x")})
		}
	}()
	var buf [8]byte
	if _, err := q.Read(buf[:]); err == nil {
		t.Fatal("expected overflow error when seq 0 missing and heap exceeds maxPackets")
	}
}

type fakeXmuxConn struct {
	closed atomic.Bool
	closes atomic.Int32
}

func (f *fakeXmuxConn) IsClosed() bool { return f.closed.Load() }
func (f *fakeXmuxConn) Close() error {
	if f.closed.CompareAndSwap(false, true) {
		f.closes.Add(1)
	}
	return nil
}

func TestXmuxRotationAndGracefulDrain(t *testing.T) {
	var created atomic.Int32
	var conns []*fakeXmuxConn
	var mu sync.Mutex
	m := NewXmuxManager(XmuxConfig{
		MaxConnections:   RangeConfig{From: 1, To: 1},
		MaxConcurrency:   RangeConfig{From: 8, To: 8},
		HMaxRequestTimes: RangeConfig{From: 2, To: 2},
		HMaxReusableSecs: RangeConfig{From: 60, To: 60},
	}, func() XmuxConn {
		fc := &fakeXmuxConn{}
		mu.Lock()
		conns = append(conns, fc)
		mu.Unlock()
		created.Add(1)
		return fc
	})
	defer m.CloseAll()

	c1 := m.Acquire()
	c1.LeftRequests.Add(-2) // hit cap while still running
	// Acquiring next rotates to c2, while c1 must remain open until Release(c1).
	c2 := m.Acquire()
	if c1 == c2 || created.Load() != 2 {
		t.Fatalf("expected rotation to new conn; created=%d", created.Load())
	}
	if c1.Conn.IsClosed() {
		t.Fatal("c1 closed prematurely while still in use")
	}
	m.Release(c1)
	if !c1.Conn.IsClosed() {
		t.Fatal("c1 should close once retired and Running hits 0")
	}
	m.Release(c2)
	if c2.Conn.IsClosed() {
		t.Fatal("c2 should remain open while healthy")
	}
}

func TestPacketPipeCoalescingAndBackpressure(t *testing.T) {
	p := NewPacketPipe(16)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = p.Write([]byte("0123456789abcdef"))
		_, _ = p.Write([]byte("GHIJ")) // blocks until reader drains
		p.Close()
	}()
	time.Sleep(20 * time.Millisecond)
	c1, err := p.ReadChunk(32)
	if err != nil || string(c1) != "0123456789abcdef" {
		t.Fatalf("chunk 1 got %q err=%v", c1, err)
	}
	c2, err := p.ReadChunk(32)
	if err != nil || string(c2) != "GHIJ" {
		t.Fatalf("chunk 2 got %q err=%v", c2, err)
	}
	if _, err := p.ReadChunk(32); err != io.EOF {
		t.Fatalf("expected EOF, got %v", err)
	}
	wg.Wait()
}
