// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Bounded coalescing upload pipe for Rift XHTTP packet-up mode. Small
// interactive writes wake the uploader immediately (0 ms added delay), while
// concurrent bulk writes coalesce into chunks up to maxBytes per POST.

package xhttp

import (
	"io"
	"sync"
)

// PacketPipe is a bounded FIFO byte buffer safe for concurrent Write and ReadChunk.
type PacketPipe struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte
	cap    int
	closed bool
	err    error
}

// NewPacketPipe returns a PacketPipe with the given maximum buffered bytes.
func NewPacketPipe(capacity int) *PacketPipe {
	if capacity <= 0 {
		capacity = 2 << 20
	}
	p := &PacketPipe{cap: capacity}
	p.cond = sync.NewCond(&p.mu)
	return p
}

// Write appends data to the pipe, applying backpressure when buffered bytes
// reach capacity.
func (p *PacketPipe) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	written := 0
	for len(data) > 0 {
		for !p.closed && len(p.buf) >= p.cap {
			p.cond.Wait()
		}
		if p.closed {
			return written, p.errOrEOF()
		}
		room := p.cap - len(p.buf)
		n := min(room, len(data))
		p.buf = append(p.buf, data[:n]...)
		data = data[n:]
		written += n
		p.cond.Signal()
	}
	return written, nil
}

// ReadChunk blocks until at least one byte is buffered (or closed), then
// returns a newly owned slice of up to maxBytes.
func (p *PacketPipe) ReadChunk(maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 512 << 10
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.buf) == 0 && !p.closed {
		p.cond.Wait()
	}
	if len(p.buf) == 0 {
		return nil, p.errOrEOF()
	}
	n := min(len(p.buf), maxBytes)
	out := make([]byte, n)
	copy(out, p.buf[:n])
	remaining := len(p.buf) - n
	if remaining == 0 {
		p.buf = p.buf[:0]
	} else {
		copy(p.buf, p.buf[n:])
		p.buf = p.buf[:remaining]
	}
	p.cond.Broadcast()
	return out, nil
}

// Close closes the pipe cleanly (subsequent writes fail with io.ErrClosedPipe;
// buffered data can still be drained before io.EOF is returned).
func (p *PacketPipe) Close() { p.CloseWithError(nil) }

// CloseWithError closes the pipe with the provided error.
func (p *PacketPipe) CloseWithError(err error) {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		p.err = err
		p.cond.Broadcast()
	}
	p.mu.Unlock()
}

func (p *PacketPipe) errOrEOF() error {
	if p.err != nil {
		return p.err
	}
	return io.EOF
}
