package main

import (
	"crypto/rand"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/kariztun/rift/rift"
)

func TestGamingProbeEchoLoop(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cAddr, sAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 2}
	cCh, sCh := make(chan []byte, 64), make(chan []byte, 64)
	cDone, sDone := make(chan struct{}), make(chan struct{})
	cliIO := &memPipeIO{rx: cCh, tx: sCh, done: cDone, peer: sAddr}
	srvIO := &memPipeIO{rx: sCh, tx: cCh, done: sDone, peer: cAddr}

	cli, err := rift.NewSession(rift.Config{Key: key, Server: false, SID: 0x1234567, Gaming: true}, cliIO)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	srv, err := rift.NewSession(rift.Config{Key: key, Server: true, SID: 0x1234567, Gaming: true}, srvIO)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			go func() {
				var hdr [3]byte
				if _, err := st.Read(hdr[:]); err == nil && hdr[0] == 0 && hdr[1] == 0 && hdr[2] == gamingProbeOp {
					serveGamingProbe(st)
					return
				}
				st.Reset()
			}()
		}
	}()

	// Prime the in-memory session pair so cli.Alive() becomes true (like a real handshake).
	prime, err := cli.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prime.Write([]byte{0, 0, gamingProbeOp, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	var ack [8]byte
	if _, err := prime.Read(ack[:]); err != nil {
		t.Fatal(err)
	}
	prime.Reset()
	deadline := time.Now().Add(2 * time.Second)
	for !cli.Alive() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	tun := &tunnel{list: []*rift.Session{cli}}
	res := runGamingProbe(tun, 10, 25*time.Millisecond, nil)
	if !res.OK {
		t.Fatalf("gaming probe failed: %+v", res)
	}
	if res.Sent != 10 || res.Recv != 10 || res.LossPct != 0 {
		t.Fatalf("unexpected counts/loss: %+v", res)
	}
}

type memPipeIO struct {
	rx, tx chan []byte
	done   chan struct{}
	once   sync.Once
	peer   net.Addr
}

func (m *memPipeIO) Send(p []byte, _ int) error {
	cp := append([]byte(nil), p...)
	select {
	case m.tx <- cp:
	case <-m.done:
		return net.ErrClosed
	default:
	}
	return nil
}

func (m *memPipeIO) Recv() ([]byte, int, net.Addr, error) {
	select {
	case p, ok := <-m.rx:
		if !ok {
			return nil, 0, nil, net.ErrClosed
		}
		return p, 0, m.peer, nil
	case <-m.done:
		return nil, 0, nil, net.ErrClosed
	}
}

func (m *memPipeIO) SendTo(p []byte, lane int, _ net.Addr) error { return m.Send(p, lane) }
func (m *memPipeIO) SetPeer(net.Addr)                            {}
func (m *memPipeIO) Close() error                                { m.once.Do(func() { close(m.done) }); return nil }
