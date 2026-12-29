// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Adapted from Project X (XTLS/Xray-core v26.12.22),
// transport/internet/splithttp/upload_queue.go.

package xhttp

import (
	"container/heap"
	"errors"
	"io"
	"sync"
	"sync/atomic"
)

var (
	errReaderExists = errors.New("xhttp: upload reader already attached")
	errQueueClosed  = errors.New("xhttp: upload queue closed")
	errQueueFull    = errors.New("xhttp: upload reorder buffer full")
)

// Packet carries either a streaming uplink reader (stream-up) or a numbered
// discrete uplink chunk (packet-up).
type Packet struct {
	Reader  io.ReadCloser
	Payload []byte
	Seq     uint64
}

// UploadQueue reorders out-of-order packet-up chunks by sequence number, or
// transparently delegates Reads to a single attached stream-up Reader.
type UploadQueue struct {
	reader        atomic.Pointer[io.ReadCloser]
	pushedPackets chan Packet
	heap          uploadHeap
	nextSeq       uint64
	maxPackets    int
	done          chan struct{}
	closeOnce     sync.Once
}

// NewUploadQueue creates a bounded UploadQueue holding up to maxPackets
// buffered out-of-order packets.
func NewUploadQueue(maxPackets int) *UploadQueue {
	if maxPackets <= 0 {
		maxPackets = 64
	}
	return &UploadQueue{
		pushedPackets: make(chan Packet, maxPackets),
		maxPackets:    maxPackets,
		done:          make(chan struct{}),
	}
}

// Push enqueues a stream reader or numbered chunk.
func (q *UploadQueue) Push(p Packet) error {
	if p.Reader != nil {
		rc := p.Reader
		if !q.reader.CompareAndSwap(nil, &rc) {
			return errReaderExists
		}
		select {
		case q.pushedPackets <- p:
			return nil
		case <-q.done:
			return errQueueClosed
		}
	}
	if q.reader.Load() != nil {
		return errReaderExists
	}
	select {
	case q.pushedPackets <- p:
		select {
		case <-q.done:
			return errQueueClosed
		default:
			return nil
		}
	case <-q.done:
		return errQueueClosed
	}
}

// Close stops the queue and closes any attached stream-up reader.
func (q *UploadQueue) Close() error {
	var err error
	q.closeOnce.Do(func() {
		close(q.done)
		if rp := q.reader.Load(); rp != nil {
			err = (*rp).Close()
		}
	})
	return err
}

// Read returns the next contiguous uplink bytes. Only one reader goroutine
// should call Read concurrently.
func (q *UploadQueue) Read(b []byte) (int, error) {
	if rp := q.reader.Load(); rp != nil {
		return (*rp).Read(b)
	}
	select {
	case <-q.done:
		return 0, io.EOF
	default:
	}

	if len(q.heap) == 0 {
		select {
		case p := <-q.pushedPackets:
			if p.Reader != nil {
				return p.Reader.Read(b)
			}
			heap.Push(&q.heap, p)
		case <-q.done:
			return 0, io.EOF
		}
	}

	for len(q.heap) > 0 {
		pkt := heap.Pop(&q.heap).(Packet)
		if pkt.Seq == q.nextSeq {
			n := copy(b, pkt.Payload)
			if n < len(pkt.Payload) {
				pkt.Payload = pkt.Payload[n:]
				heap.Push(&q.heap, pkt)
			} else {
				q.nextSeq = pkt.Seq + 1
			}
			if n == 0 && len(pkt.Payload) == 0 {
				// Empty chunk advances seq without returning a bogus 0-byte read.
				continue
			}
			return n, nil
		}
		if pkt.Seq > q.nextSeq {
			if len(q.heap) >= q.maxPackets {
				return 0, errQueueFull
			}
			heap.Push(&q.heap, pkt)
			select {
			case p := <-q.pushedPackets:
				if p.Reader != nil {
					return p.Reader.Read(b)
				}
				heap.Push(&q.heap, p)
			case <-q.done:
				return 0, io.EOF
			}
		}
		// Duplicate/old packet (pkt.Seq < q.nextSeq): discard and continue.
	}
	return 0, io.EOF
}

type uploadHeap []Packet

func (h uploadHeap) Len() int           { return len(h) }
func (h uploadHeap) Less(i, j int) bool { return h[i].Seq < h[j].Seq }
func (h uploadHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

func (h *uploadHeap) Push(x any) {
	*h = append(*h, x.(Packet))
}

func (h *uploadHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}
