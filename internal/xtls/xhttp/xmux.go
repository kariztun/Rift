// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Adapted from Project X (XTLS/Xray-core v26.12.22),
// transport/internet/splithttp/mux.go.
// Adds mutex protection and graceful CloseAll for Rift's pooled lifecycle.

package xhttp

import (
	"crypto/rand"
	"math"
	"math/big"
	"sync"
	"sync/atomic"
	"time"
)

// XmuxConn is implemented by each pooled HTTP transport managed by XmuxManager.
type XmuxConn interface {
	IsClosed() bool
	Close() error
}

// XmuxConfig bounds connection reuse and concurrency across rotated transports.
type XmuxConfig struct {
	MaxConcurrency   RangeConfig
	MaxConnections   RangeConfig
	CMaxReuseTimes   RangeConfig
	HMaxRequestTimes RangeConfig
	HMaxReusableSecs RangeConfig
	HKeepAlivePeriod int64
}

// DefaultXmuxConfig returns balanced rotation limits suited for long-lived
// Rift tunnels behind CDNs and stateful DPI middleboxes.
func DefaultXmuxConfig() XmuxConfig {
	return XmuxConfig{
		MaxConnections:   RangeConfig{From: 2, To: 4},
		MaxConcurrency:   RangeConfig{From: 16, To: 32},
		HMaxRequestTimes: RangeConfig{From: 600, To: 900},
		HMaxReusableSecs: RangeConfig{From: 1800, To: 3000},
		HKeepAlivePeriod: 30,
	}
}

// XmuxClient tracks one managed transport instance and drains it gracefully
// once its reuse count, request limit, or lifetime expires.
type XmuxClient struct {
	Conn         XmuxConn
	Running      atomic.Int32
	leftUsage    int32
	LeftRequests atomic.Int32
	UnreusableAt time.Time
	NotUsed      atomic.Bool
}

// AddRunning increments the count of active streams/requests on this client.
func (c *XmuxClient) AddRunning() { c.Running.Add(1) }

// DoneRunning decrements active usage and closes the underlying transport if
// it has already been retired.
func (c *XmuxClient) DoneRunning() {
	c.Running.Add(-1)
	c.maybeClose()
}

// ShouldRotate reports whether this client has hit its request cap, age cap,
// or closed state and should be replaced for new requests.
func (c *XmuxClient) ShouldRotate(now time.Time) bool {
	if c.Conn.IsClosed() || c.NotUsed.Load() || c.LeftRequests.Load() <= 0 {
		return true
	}
	return !c.UnreusableAt.IsZero() && now.After(c.UnreusableAt)
}

func (c *XmuxClient) maybeClose() {
	if c.NotUsed.Load() && c.Running.Load() <= 0 {
		_ = c.Conn.Close()
	}
}

// XmuxManager manages a rotating pool of HTTP transports.
type XmuxManager struct {
	mu          sync.Mutex
	cfg         XmuxConfig
	concurrency int32
	connections int32
	newConn     func() XmuxConn
	clients     []*XmuxClient
	closed      bool
}

// NewXmuxManager constructs a thread-safe XmuxManager using cfg and newConn.
func NewXmuxManager(cfg XmuxConfig, newConn func() XmuxConn) *XmuxManager {
	return &XmuxManager{
		cfg:         cfg,
		concurrency: cfg.MaxConcurrency.Rand(),
		connections: cfg.MaxConnections.Rand(),
		newConn:     newConn,
	}
}

func (m *XmuxManager) newClientLocked() *XmuxClient {
	c := &XmuxClient{
		Conn:      m.newConn(),
		leftUsage: -1,
	}
	if x := m.cfg.CMaxReuseTimes.Rand(); x > 0 {
		c.leftUsage = x - 1
	}
	c.LeftRequests.Store(math.MaxInt32)
	if x := m.cfg.HMaxRequestTimes.Rand(); x > 0 {
		c.LeftRequests.Store(x)
	}
	if x := m.cfg.HMaxReusableSecs.Rand(); x > 0 {
		c.UnreusableAt = time.Now().Add(time.Duration(x) * time.Second)
	}
	m.clients = append(m.clients, c)
	return c
}

// Acquire selects or creates a healthy transport and increments Running.
// Callers must invoke Release(client) when the request/stream completes.
func (m *XmuxManager) Acquire() *XmuxClient {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	now := time.Now()
	for i := 0; i < len(m.clients); {
		c := m.clients[i]
		if c.Conn.IsClosed() || c.leftUsage == 0 || c.LeftRequests.Load() <= 0 ||
			(!c.UnreusableAt.IsZero() && now.After(c.UnreusableAt)) {
			c.NotUsed.Store(true)
			c.maybeClose()
			m.clients = append(m.clients[:i], m.clients[i+1:]...)
			continue
		}
		i++
	}

	var chosen *XmuxClient
	switch {
	case len(m.clients) == 0:
		chosen = m.newClientLocked()
	case m.connections > 0 && int32(len(m.clients)) < m.connections:
		chosen = m.newClientLocked()
	default:
		var cand []*XmuxClient
		if m.concurrency > 0 {
			for _, c := range m.clients {
				if c.Running.Load() < m.concurrency {
					cand = append(cand, c)
				}
			}
		} else {
			cand = m.clients
		}
		if len(cand) == 0 {
			chosen = m.newClientLocked()
		} else {
			idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(cand))))
			if err != nil {
				chosen = cand[0]
			} else {
				chosen = cand[idx.Int64()]
			}
			if chosen.leftUsage > 0 {
				chosen.leftUsage--
			}
		}
	}
	chosen.AddRunning()
	return chosen
}

// Release releases one usage count previously returned by Acquire.
func (m *XmuxManager) Release(c *XmuxClient) {
	if c != nil {
		c.DoneRunning()
	}
}

// Retire marks c unusable for future requests and closes it once idle.
func (m *XmuxManager) Retire(c *XmuxClient) {
	if c == nil {
		return
	}
	m.mu.Lock()
	c.NotUsed.Store(true)
	for i, cur := range m.clients {
		if cur == c {
			m.clients = append(m.clients[:i], m.clients[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	c.maybeClose()
}

// CloseAll immediately closes every managed transport and prevents new ones.
func (m *XmuxManager) CloseAll() {
	m.mu.Lock()
	m.closed = true
	clients := m.clients
	m.clients = nil
	m.mu.Unlock()
	for _, c := range clients {
		c.NotUsed.Store(true)
		_ = c.Conn.Close()
	}
}

// ActiveCount returns the number of currently active non-retired transports.
func (m *XmuxManager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.clients)
}
