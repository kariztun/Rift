package rift

import (
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/hkdf"
)

// The sudoku carrier layers a clean-room MIT 6-bit printable-ASCII wire codec
// underneath the stealth transport: sudoku(stealth(rift_frames)). Inspired by
// the low-entropy printable-ASCII design (and bandwidth-optimized 6-bit mode),
// every wire byte is drawn from a key-derived Fisher-Yates shuffled alphabet of
// 96 printable ASCII bytes (0x20..0x7e plus '\n'): 64 data symbols, 1 flush
// marker, and 31 arbitrary inline padding bytes. Because the table is derived
// per PSK via HKDF-SHA256, different deployments never share a static byte
// histogram while keeping full PSK authentication, probe silence, and ChaCha20
// confidentiality underneath.

const (
	sudokuTableSalt   = "Rift-sudoku-v2-salt"
	sudokuTableInfo   = "sudoku-table"
	sudokuPadCadMin   = 64
	sudokuPadCadSpan  = 97 // 64..160 data symbols between padding chars (~0.9% overhead)
	sudokuSmallBufCap = 4096
	sudokuBigBufCap   = 65536
)

const (
	sudokuDecPad     int8 = -1
	sudokuDecFlush   int8 = -2
	sudokuDecInvalid int8 = -3
)

type sudokuTable struct {
	enc   [64]byte
	dec   [256]int8
	pads  [31]byte
	flush byte
}

func newSudokuTable(psk []byte) *sudokuTable {
	var pool [96]byte
	for i := 0; i < 95; i++ {
		pool[i] = byte(0x20 + i)
	}
	pool[95] = '\n'

	// Deterministic Fisher-Yates shuffle keyed by HKDF-SHA256(psk).
	var seed uint64
	if len(psk) > 0 {
		r := hkdf.New(sha256.New, psk, []byte(sudokuTableSalt), []byte(sudokuTableInfo))
		var seedBuf [8]byte
		if _, err := io.ReadFull(r, seedBuf[:]); err == nil {
			seed = binary.BigEndian.Uint64(seedBuf[:])
		}
	}
	if seed == 0 {
		seed = 0xd1b54a32d192ed03
	}
	for i := len(pool) - 1; i > 0; i-- {
		j := int(xorshift64(&seed) % uint64(i+1))
		pool[i], pool[j] = pool[j], pool[i]
	}

	tbl := &sudokuTable{}
	for i := range tbl.dec {
		tbl.dec[i] = sudokuDecInvalid
	}
	for v := 0; v < 64; v++ {
		b := pool[v]
		tbl.enc[v] = b
		tbl.dec[b] = int8(v)
	}
	tbl.flush = pool[64]
	tbl.dec[tbl.flush] = sudokuDecFlush
	for i := 0; i < 31; i++ {
		b := pool[65+i]
		tbl.pads[i] = b
		tbl.dec[b] = sudokuDecPad
	}
	return tbl
}

func (t *sudokuTable) isWireByte(b byte) bool {
	return t.dec[b] != sudokuDecInvalid
}

var errSudokuInvalidWire = errors.New("sudoku: invalid wire byte")

func nextSudokuPad(rng *uint64) int {
	return sudokuPadCadMin + int(xorshift64(rng)%sudokuPadCadSpan)
}

func sudokuSeed() uint64 {
	var b [8]byte
	if _, err := crand.Read(b[:]); err == nil {
		if s := binary.LittleEndian.Uint64(b[:]); s != 0 {
			return s
		}
	}
	return 0xd1b54a32d192ed03
}

type sudokuConn struct {
	conn net.Conn
	tbl  *sudokuTable

	wmu          sync.Mutex
	rng          uint64
	symsSincePad int
	nextPad      int
	wbuf         []byte

	rmu         sync.Mutex
	decAcc      uint32
	decBits     uint
	rawBuf      []byte
	rawPos      int
	rawEnd      int
	promoteRead bool
	readErr     error
}

func newSudokuConn(conn net.Conn, tbl *sudokuTable) *sudokuConn {
	seed := sudokuSeed()
	nextPad := nextSudokuPad(&seed)
	return &sudokuConn{
		conn:    conn,
		tbl:     tbl,
		rng:     seed,
		nextPad: nextPad,
		rawBuf:  make([]byte, sudokuSmallBufCap),
	}
}

// NetConn lets rawTCP() unwrap stealthConn -> sudokuConn -> *net.TCPConn.
func (c *sudokuConn) NetConn() net.Conn { return c.conn }

func (c *sudokuConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()

	tbl := c.tbl
	// Worst-case size: 4/3 data symbols + sparse pad (1 per >=64 syms) + 1 flush marker.
	need := len(p)*2 + 16
	if cap(c.wbuf) < need {
		c.wbuf = make([]byte, need)
	}
	out := c.wbuf[:need]
	j := 0

	emit := func(v byte) {
		if c.symsSincePad >= c.nextPad {
			out[j] = tbl.pads[int(xorshift64(&c.rng)%uint64(len(tbl.pads)))]
			j++
			c.symsSincePad = 0
			c.nextPad = nextSudokuPad(&c.rng)
		}
		out[j] = tbl.enc[v]
		j++
		c.symsSincePad++
	}

	i := 0
	for i+3 <= len(p) {
		b0, b1, b2 := p[i], p[i+1], p[i+2]
		if c.symsSincePad+4 <= c.nextPad {
			out[j] = tbl.enc[b0>>2]
			out[j+1] = tbl.enc[((b0&0x03)<<4)|(b1>>4)]
			out[j+2] = tbl.enc[((b1&0x0f)<<2)|(b2>>6)]
			out[j+3] = tbl.enc[b2&0x3f]
			j += 4
			c.symsSincePad += 4
		} else {
			emit(b0 >> 2)
			emit(((b0 & 0x03) << 4) | (b1 >> 4))
			emit(((b1 & 0x0f) << 2) | (b2 >> 6))
			emit(b2 & 0x3f)
		}
		i += 3
	}

	switch len(p) - i {
	case 1:
		b0 := p[i]
		emit(b0 >> 2)
		emit((b0 & 0x03) << 4)
		out[j] = tbl.flush
		j++
	case 2:
		b0, b1 := p[i], p[i+1]
		emit(b0 >> 2)
		emit(((b0 & 0x03) << 4) | (b1 >> 4))
		emit((b1 & 0x0f) << 2)
		out[j] = tbl.flush
		j++
	}

	c.wbuf = out[:j]
	if err := writeFull(c.conn, c.wbuf); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *sudokuConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.rmu.Lock()
	defer c.rmu.Unlock()

	tbl := c.tbl
	written := 0
	for written < len(p) {
		if c.rawPos >= c.rawEnd {
			if written > 0 {
				return written, nil
			}
			if c.readErr != nil {
				err := c.readErr
				c.readErr = nil
				return 0, err
			}
			if c.promoteRead && cap(c.rawBuf) < sudokuBigBufCap {
				c.rawBuf = make([]byte, sudokuBigBufCap)
				c.promoteRead = false
			}
			n, err := c.conn.Read(c.rawBuf)
			if n == 0 {
				return 0, err
			}
			if n >= sudokuSmallBufCap/2 && cap(c.rawBuf) < sudokuBigBufCap {
				c.promoteRead = true
			}
			c.rawPos = 0
			c.rawEnd = n
			if err != nil {
				c.readErr = err
			}
		}

		// Fast path: decode full 4-symbol -> 3-byte aligned groups with zero pending bits.
		if c.decBits == 0 {
			for written+3 <= len(p) && c.rawPos+4 <= c.rawEnd {
				v0 := tbl.dec[c.rawBuf[c.rawPos]]
				v1 := tbl.dec[c.rawBuf[c.rawPos+1]]
				v2 := tbl.dec[c.rawBuf[c.rawPos+2]]
				v3 := tbl.dec[c.rawBuf[c.rawPos+3]]
				if (v0 | v1 | v2 | v3) < 0 {
					break
				}
				p[written] = byte((v0 << 2) | (v1 >> 4))
				p[written+1] = byte(((v1 & 0x0f) << 4) | (v2 >> 2))
				p[written+2] = byte(((v2 & 0x03) << 6) | v3)
				written += 3
				c.rawPos += 4
			}
			if written == len(p) {
				break
			}
			if c.rawPos >= c.rawEnd {
				continue
			}
		}

		d := tbl.dec[c.rawBuf[c.rawPos]]
		c.rawPos++
		switch d {
		case sudokuDecPad:
			continue
		case sudokuDecFlush:
			c.decAcc = 0
			c.decBits = 0
			if written > 0 {
				return written, nil
			}
		case sudokuDecInvalid:
			if written > 0 {
				return written, errSudokuInvalidWire
			}
			return 0, errSudokuInvalidWire
		default:
			c.decAcc = (c.decAcc << 6) | uint32(d)
			c.decBits += 6
			if c.decBits >= 8 {
				c.decBits -= 8
				p[written] = byte(c.decAcc >> c.decBits)
				written++
				c.decAcc &= (uint32(1) << c.decBits) - 1
			}
		}
	}
	return written, nil
}

func (c *sudokuConn) Close() error                       { return c.conn.Close() }
func (c *sudokuConn) LocalAddr() net.Addr                { return c.conn.LocalAddr() }
func (c *sudokuConn) RemoteAddr() net.Addr               { return c.conn.RemoteAddr() }
func (c *sudokuConn) SetDeadline(t time.Time) error      { return c.conn.SetDeadline(t) }
func (c *sudokuConn) SetReadDeadline(t time.Time) error  { return c.conn.SetReadDeadline(t) }
func (c *sudokuConn) SetWriteDeadline(t time.Time) error { return c.conn.SetWriteDeadline(t) }

// NewSudokuPoolClient dials a TCP pool wrapped in sudoku(stealth(...)) using a PSK-derived alphabet.
func NewSudokuPoolClient(peer string, conns int, key []byte, opt StealthClientOptions) (*TCPPoolClient, error) {
	tbl := newSudokuTable(key)
	return newWrappedStealthPoolClient(peer, conns, key, opt, func(raw net.Conn) net.Conn {
		return newSudokuConn(raw, tbl)
	}, true)
}

// NewSudokuPoolServer listens on addr for sudoku(stealth(...)) pool connections.
func NewSudokuPoolServer(addr string, key []byte, cc *TCPCC) (*TCPPoolServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	tbl := newSudokuTable(key)
	sln, err := newStealthListener(tunedListener{ln, cc}, key, func(raw net.Conn) net.Conn {
		return newSudokuConn(raw, tbl)
	}, true)
	if err != nil {
		return nil, err
	}
	return newPoolServer(sln, cc), nil
}
