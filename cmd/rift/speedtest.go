package main

// Built-in speed test through the live tunnel.
//
// A stream whose 2-byte target header is 0 (never a real port) goes to the server's speed-test handler instead of a
// local service, so no test service or extra port is needed on either side. After the header the client sends
// one op byte and a big-endian uint64 size:
//
//	'D' (download): the server writes size bytes and closes its side.
//	'U' (upload):   the client writes size bytes and closes its side; the server answers with the uint64 count it read.
//
// The client side is the /speedtest endpoint on the metrics address (127.0.0.1 only):
//
//	curl '127.0.0.1:19700/speedtest?dir=down&mb=10'
//
// With -sessions N (2.3.0) the test runs one stream on every live session at once, each moving its share of the
// size, and reports the total over the wall time ("sessions" says how many took part). The server side is unchanged:
// it only ever sees ordinary speed-test streams.
//
// streams=N (2.4.18, 1-32, default 16 since 3.3.0; was 8) runs N streams on every session, the way real users load a
// tunnel with many connections. On a direct pool each stream rides one TCP connection (stream pinning), so a single
// stream shows what one connection does and N streams what the tunnel does. streams=1 is the pre-2.4.18 single-stream
// test. 16 is the auto-mode/`rift speedtest` default so the figure reflects multi-connection capacity rather than
// one connection's share.

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kariztun/rift/rift"
)

const (
	speedTestPort  = 0
	speedTestMaxMB = 256
	speedTestLimit = 3 * time.Minute
	// speedTestStreamsMax is the accepted streams= range (1..32); speedTestStreamsDefault is used when it is absent
	// or out of range (3.3.0: 16, was 8).
	speedTestStreamsMax     = 32
	speedTestStreamsDefault = 16
)

var speedChunk = make([]byte, 32<<10)

// serveSpeedTest runs on the server for a stream whose header asked for target 0.
func serveSpeedTest(st *rift.Stream) {
	var op [1]byte
	if _, err := io.ReadFull(st, op[:]); err != nil {
		st.Reset()
		return
	}
	if op[0] == updateRelayOp {
		serveUpdateRelay(st)
		return
	}
	if op[0] == gamingProbeOp {
		serveGamingProbe(st)
		return
	}
	var sz [8]byte
	if _, err := io.ReadFull(st, sz[:]); err != nil {
		st.Reset()
		return
	}
	size := binary.BigEndian.Uint64(sz[:])
	if size > speedTestMaxMB<<20 {
		st.Reset()
		return
	}
	switch op[0] {
	case 'D':
		if err := writeN(st, size); err != nil {
			st.Reset()
			return
		}
		st.CloseWrite()
	case 'U':
		n, err := io.Copy(io.Discard, io.LimitReader(st, int64(size)+1))
		if err != nil {
			st.Reset()
			return
		}
		var ack [8]byte
		binary.BigEndian.PutUint64(ack[:], uint64(n))
		st.Write(ack[:])
		st.CloseWrite()
	default:
		st.Reset()
	}
}

func writeN(w io.Writer, n uint64) error {
	for n > 0 {
		c := speedChunk
		if uint64(len(c)) > n {
			c = c[:n]
		}
		if _, err := w.Write(c); err != nil {
			return err
		}
		n -= uint64(len(c))
	}
	return nil
}

type speedResult struct {
	Dir      string  `json:"dir"`
	Bytes    uint64  `json:"bytes"`
	Seconds  float64 `json:"seconds"`
	MBps     float64 `json:"mb_per_s"`
	Mbit     float64 `json:"mbit_per_s"`
	OK       bool    `json:"ok"`
	Error    string  `json:"error,omitempty"`
	Sessions int     `json:"sessions"` // sessions the test ran on in parallel (2.3.0)
	Streams  int     `json:"streams"`  // streams per session (2.4.18)
}

// runSpeedTest moves size bytes in one direction through every live session of tun at once, streams streams on
// each (size split between them all), and times the whole.
func runSpeedTest(tun *tunnel, dir string, size uint64, streams int, done <-chan struct{}) speedResult {
	list := tun.live()
	streams = max(streams, 1)
	if len(list) == 0 {
		return speedResult{Dir: dir, Bytes: size, Error: "tunnel is not connected", Sessions: len(tun.list), Streams: streams}
	}
	if len(list) == 1 && streams == 1 {
		r := speedOne(list[0], dir, size, done)
		r.Sessions, r.Streams = 1, 1
		return r
	}
	var jobs []*rift.Session
	for _, s := range list {
		for range streams {
			jobs = append(jobs, s)
		}
	}
	part := size / uint64(len(jobs))
	parts := make([]speedResult, len(jobs))
	var wg sync.WaitGroup
	t0 := time.Now()
	for i, s := range jobs {
		n := part
		if i == 0 {
			n += size - part*uint64(len(jobs)) // the remainder
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			parts[i] = speedOne(s, dir, n, done)
		}()
	}
	wg.Wait()
	res := speedResult{Dir: dir, Bytes: size, Sessions: len(list), Streams: streams}
	for i, p := range parts {
		if !p.OK {
			res.Error = fmt.Sprintf("stream %d of %d: %s", i+1, len(jobs), p.Error)
			return res
		}
	}
	sec := time.Since(t0).Seconds()
	if sec < 1e-6 {
		sec = 1e-6
	}
	res.Seconds = sec
	res.MBps = float64(size) / 1e6 / sec
	res.Mbit = res.MBps * 8
	res.OK = true
	return res
}

// speedOne moves size bytes in one direction through one stream of sess and times it. done (the HTTP
// request's context) aborts the transfer when the caller walks away — without it an abandoned /speedtest
// kept up to sessions×32 streams running until the 3-minute cap (audit 2026-10-21).
func speedOne(sess *rift.Session, dir string, size uint64, done <-chan struct{}) speedResult {
	res := speedResult{Dir: dir, Bytes: size}
	if !sess.Alive() {
		res.Error = "tunnel is not connected"
		return res
	}
	st, err := sess.OpenStream()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	fail := func(err error) speedResult { st.Reset(); res.Error = err.Error(); return res }
	timer := time.AfterFunc(speedTestLimit, st.Reset)
	defer timer.Stop()
	fin := make(chan struct{})
	defer close(fin) // the watcher below must not linger for the full limit after an early return
	if done != nil {
		go func() {
			select {
			case <-done:
				st.Reset()
			case <-fin:
			case <-time.After(speedTestLimit):
			}
		}()
	}
	var hdr [11]byte
	binary.BigEndian.PutUint16(hdr[:2], speedTestPort)
	hdr[2] = 'D'
	if dir == "up" {
		hdr[2] = 'U'
	}
	binary.BigEndian.PutUint64(hdr[3:], size)
	t0 := time.Now()
	if _, err := st.Write(hdr[:]); err != nil {
		return fail(err)
	}
	if dir == "up" {
		if err := writeN(st, size); err != nil {
			return fail(err)
		}
		st.CloseWrite()
		var ack [8]byte
		if _, err := io.ReadFull(st, ack[:]); err != nil {
			return fail(fmt.Errorf("no answer from the server (is it running rift 1.8.1 or newer?): %w", err))
		}
		if got := binary.BigEndian.Uint64(ack[:]); got != size {
			return fail(fmt.Errorf("server received %d of %d bytes", got, size))
		}
	} else {
		st.CloseWrite()
		n, err := io.Copy(io.Discard, st)
		if err != nil {
			return fail(err)
		}
		if uint64(n) != size {
			return fail(fmt.Errorf("received %d of %d bytes (is the server running rift 1.8.1 or newer?)", n, size))
		}
	}
	sec := time.Since(t0).Seconds()
	if sec < 1e-6 {
		sec = 1e-6
	}
	res.Seconds = sec
	res.MBps = float64(size) / 1e6 / sec
	res.Mbit = res.MBps * 8
	res.OK = true
	return res
}

// speedTestStreams parses /speedtest's streams= parameter: 1..speedTestStreamsMax, else the default (3.3.0: 16, so
// auto mode and `rift speedtest` measure multi-stream capacity; before: 8).
func speedTestStreams(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > speedTestStreamsMax {
		return speedTestStreamsDefault
	}
	return n
}

// speedTestHandler serves /speedtest?dir=down|up&mb=N on the client's metrics address, one test at a time per tunnel.
func speedTestHandler(tun *tunnel) http.HandlerFunc {
	var busy atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		if !busy.CompareAndSwap(false, true) {
			http.Error(w, "speedtest already running", http.StatusTooManyRequests)
			return
		}
		defer busy.Store(false)
		dir := r.URL.Query().Get("dir")
		if dir != "up" {
			dir = "down"
		}
		streams := speedTestStreams(r.URL.Query().Get("streams"))
		var size uint64
		if kbRaw := r.URL.Query().Get("kb"); kbRaw != "" {
			if kb, kerr := strconv.Atoi(kbRaw); kerr == nil && kb >= 1 && kb <= 1024 {
				size = uint64(kb) << 10
			}
		}
		if size == 0 {
			mb, err := strconv.Atoi(r.URL.Query().Get("mb"))
			if err != nil || mb < 1 {
				mb = 10
			}
			mb = min(mb, speedTestMaxMB*streams) // the server's cap is per stream, and mb is split between the streams
			size = uint64(mb) << 20
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(runSpeedTest(tun, dir, size, streams, r.Context().Done()))
	}
}

const gamingProbeOp = 'G'

type gamingProbeResult struct {
	OK          bool    `json:"ok"`
	Unsupported bool    `json:"unsupported,omitempty"`
	Sent        int     `json:"sent"`
	Recv        int     `json:"recv"`
	AvgMS       float64 `json:"avg_ms"`
	MinMS       float64 `json:"min_ms"`
	MaxMS       float64 `json:"max_ms"`
	JitterMS    float64 `json:"jitter_ms"`
	LossPct     float64 `json:"loss_pct"`
	Error       string  `json:"error,omitempty"`
}

func serveGamingProbe(st *rift.Stream) {
	timer := time.AfterFunc(60*time.Second, st.Reset)
	defer timer.Stop()
	var buf [8]byte
	for {
		if _, err := io.ReadFull(st, buf[:]); err != nil {
			return
		}
		if _, err := st.Write(buf[:]); err != nil {
			return
		}
	}
}

func runGamingProbe(tun *tunnel, count int, interval time.Duration, done <-chan struct{}) gamingProbeResult {
	list := tun.live()
	if len(list) == 0 {
		return gamingProbeResult{Error: "tunnel is not connected"}
	}
	sess := list[0]
	if count < 5 {
		count = 5
	}
	if count > 200 {
		count = 200
	}
	if interval < 20*time.Millisecond {
		interval = 20 * time.Millisecond
	}
	if interval > 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}
	before := sess.Stats()
	st, err := sess.OpenStream()
	if err != nil {
		return gamingProbeResult{Error: err.Error()}
	}
	safety := time.Duration(count)*interval + 6*time.Second
	if safety < 20*time.Second {
		safety = 20 * time.Second
	}
	fin := make(chan struct{})
	defer close(fin)
	timer := time.AfterFunc(safety, st.Reset)
	defer timer.Stop()
	if done != nil {
		go func() {
			select {
			case <-done:
				st.Reset()
			case <-fin:
			}
		}()
	}
	hdr := [3]byte{0, 0, gamingProbeOp}
	if _, err := st.Write(hdr[:]); err != nil {
		st.Reset()
		return gamingProbeResult{Error: err.Error()}
	}

	type echoItem struct {
		seq uint32
		at  time.Time
	}
	rxCh := make(chan echoItem, count+4)
	go func() {
		defer close(rxCh)
		var buf [8]byte
		for {
			if _, err := io.ReadFull(st, buf[:]); err != nil {
				return
			}
			seq := binary.BigEndian.Uint32(buf[:4])
			select {
			case rxCh <- echoItem{seq: seq, at: time.Now()}:
			default:
			}
		}
	}()

	sentAt := make([]time.Time, count+1)
	rtts := make([]float64, 0, count)
	seen := make([]bool, count+1)
	sent := 0
	recv := 0
	streamClosed := false

	drainItem := func(it echoItem) {
		if int(it.seq) >= 1 && int(it.seq) <= sent && !seen[it.seq] {
			seen[it.seq] = true
			recv++
			ms := it.at.Sub(sentAt[it.seq]).Seconds() * 1000
			if ms < 0 {
				ms = 0
			}
			rtts = append(rtts, ms)
		}
	}

	var pkt [8]byte
	const probeTag = 0x52494654
	for seq := 1; seq <= count; seq++ {
		if done != nil {
			select {
			case <-done:
				streamClosed = true
			default:
			}
			if streamClosed {
				break
			}
		}
	nonblock:
		for {
			select {
			case it, ok := <-rxCh:
				if !ok {
					streamClosed = true
					break nonblock
				}
				drainItem(it)
			default:
				break nonblock
			}
		}
		if streamClosed {
			break
		}
		binary.BigEndian.PutUint32(pkt[:4], uint32(seq))
		binary.BigEndian.PutUint32(pkt[4:], probeTag)
		sentAt[seq] = time.Now()
		if _, err := st.Write(pkt[:]); err != nil {
			streamClosed = true
			break
		}
		sent = seq
		if seq < count {
			t := time.NewTimer(interval)
			select {
			case <-t.C:
			case <-done:
				t.Stop()
				streamClosed = true
			}
		}
	}

	drainWait := 5 * interval
	if drainWait < 500*time.Millisecond {
		drainWait = 500 * time.Millisecond
	}
	if drainWait > 1500*time.Millisecond {
		drainWait = 1500 * time.Millisecond
	}
	if !streamClosed && recv < sent {
		deadline := time.NewTimer(drainWait)
	drainLoop:
		for recv < sent {
			select {
			case it, ok := <-rxCh:
				if !ok {
					streamClosed = true
					break drainLoop
				}
				drainItem(it)
			case <-deadline.C:
				break drainLoop
			case <-done:
				break drainLoop
			}
		}
		deadline.Stop()
	}
	_ = st.CloseWrite()
	st.Reset()

	if sent == 0 {
		return gamingProbeResult{Unsupported: streamClosed, Error: "gaming probe aborted"}
	}
	if recv == 0 && streamClosed && sent <= 3 {
		return gamingProbeResult{Sent: sent, Unsupported: true, Error: "server does not support gaming probe"}
	}
	echoLoss := 100 * float64(sent-recv) / float64(sent)
	after := sess.Stats()
	lossPct := echoLoss
	if dPkts := after.PktsOut - before.PktsOut; dPkts >= 5 && after.Retrans >= before.Retrans {
		wireLoss := 100 * float64(after.Retrans-before.Retrans) / float64(dPkts)
		if wireLoss > 100 {
			wireLoss = 100
		}
		if wireLoss > lossPct {
			lossPct = wireLoss
		}
	}
	if recv == 0 || recv < max(1, sent/2) {
		return gamingProbeResult{
			Sent:    sent,
			Recv:    recv,
			LossPct: round1(lossPct),
			Error:   fmt.Sprintf("%.0f%% packet loss (%d/%d echoes)", lossPct, recv, sent),
		}
	}
	minMS, maxMS, sum := rtts[0], rtts[0], 0.0
	var jsum float64
	for i, v := range rtts {
		if v < minMS {
			minMS = v
		}
		if v > maxMS {
			maxMS = v
		}
		sum += v
		if i > 0 {
			d := v - rtts[i-1]
			if d < 0 {
				d = -d
			}
			jsum += d
		}
	}
	avgMS := sum / float64(len(rtts))
	jitterMS := 0.0
	if len(rtts) > 1 {
		jitterMS = jsum / float64(len(rtts)-1)
	}
	return gamingProbeResult{
		OK:       true,
		Sent:     sent,
		Recv:     recv,
		AvgMS:    round1(avgMS),
		MinMS:    round1(minMS),
		MaxMS:    round1(maxMS),
		JitterMS: round1(jitterMS),
		LossPct:  round1(lossPct),
	}
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

func gamingProbeHandler(tun *tunnel) http.HandlerFunc {
	var busy atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		if !busy.CompareAndSwap(false, true) {
			http.Error(w, "gaming probe already running", http.StatusTooManyRequests)
			return
		}
		defer busy.Store(false)
		n := 50
		if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v > 0 {
			n = v
		}
		if n < 5 {
			n = 5
		}
		if n > 200 {
			n = 200
		}
		intMS := 100
		if v, err := strconv.Atoi(r.URL.Query().Get("interval")); err == nil && v > 0 {
			intMS = v
		}
		if intMS < 20 {
			intMS = 20
		}
		if intMS > 500 {
			intMS = 500
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(runGamingProbe(tun, n, time.Duration(intMS)*time.Millisecond, r.Context().Done()))
	}
}
