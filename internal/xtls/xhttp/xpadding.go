// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Adapted from Project X (XTLS/Xray-core v26.12.22),
// transport/internet/splithttp/xpadding.go.

package xhttp

import (
	"crypto/rand"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/http2/hpack"
)

// PaddingMethod selects how XHTTP padding strings are generated.
type PaddingMethod string

const (
	PaddingMethodRepeatX  PaddingMethod = "repeat-x"
	PaddingMethodTokenish PaddingMethod = "tokenish"

	PlacementHeader        = "header"
	PlacementCookie        = "cookie"
	PlacementQuery         = "query"
	PlacementQueryInHeader = "queryInHeader"

	DefaultPaddingKey    = "x_padding"
	DefaultPaddingHeader = "X-Padding"

	charsetBase62                = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	avgHuffmanBytesPerCharBase62 = 0.8
	validationTolerance          = 2
)

// DefaultPaddingRange matches Xray-core's default XHTTP padding window.
var DefaultPaddingRange = RangeConfig{From: 100, To: 1000}

// RangeConfig represents an inclusive integer range [From, To].
type RangeConfig struct {
	From int32
	To   int32
}

// Rand returns a cryptographically random value within [From, To].
func (r RangeConfig) Rand() int32 {
	if r.To <= r.From {
		return r.From
	}
	span := int64(r.To) - int64(r.From) + 1
	n, err := rand.Int(rand.Reader, big.NewInt(span))
	if err != nil {
		return r.From
	}
	return r.From + int32(n.Int64())
}

// ParseRange parses "from-to" or a single integer "n", falling back to def on empty/invalid input.
func ParseRange(s string, def RangeConfig) RangeConfig {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	if a, b, ok := strings.Cut(s, "-"); ok {
		from, err1 := strconv.Atoi(strings.TrimSpace(a))
		to, err2 := strconv.Atoi(strings.TrimSpace(b))
		if err1 != nil || err2 != nil || from < 0 || to < from || to > 65536 {
			return def
		}
		return RangeConfig{From: int32(from), To: int32(to)}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 || v > 65536 {
		return def
	}
	return RangeConfig{From: int32(v), To: int32(v)}
}

// PlacementConfig defines where padding is emitted or read.
type PlacementConfig struct {
	Placement string
	Key       string
	Header    string
	RawURL    string
}

func randStringFromCharset(n int, charset string) (string, bool) {
	if n <= 0 || len(charset) == 0 {
		return "", false
	}
	m := len(charset)
	limit := byte(256 - (256 % m))
	result := make([]byte, n)
	buf := make([]byte, 256)
	i := 0
	for i < n {
		if _, err := rand.Read(buf); err != nil {
			return "", false
		}
		for _, rb := range buf {
			if rb >= limit {
				continue
			}
			result[i] = charset[int(rb)%m]
			i++
			if i == n {
				break
			}
		}
	}
	return string(result), true
}

// GenerateTokenishPaddingBase62 builds a base62 string whose HPACK/QPACK
// Huffman-encoded length matches targetHuffmanBytes within ±validationTolerance.
func GenerateTokenishPaddingBase62(targetHuffmanBytes int) string {
	n := int(math.Ceil(float64(targetHuffmanBytes) / avgHuffmanBytesPerCharBase62))
	if n < 1 {
		n = 1
	}
	s, ok := randStringFromCharset(n, charsetBase62)
	if !ok {
		return ""
	}
	const maxIter = 150
	adjustChar := byte('X')
	for range maxIter {
		cur := int(hpack.HuffmanEncodeLength(s))
		diff := cur - targetHuffmanBytes
		if diff < 0 {
			diff = -diff
		}
		if diff <= validationTolerance {
			return s
		}
		if cur < targetHuffmanBytes {
			s += string(adjustChar)
			if adjustChar == 'X' {
				adjustChar = 'Z'
			} else {
				adjustChar = 'X'
			}
		} else {
			if len(s) <= 1 {
				return s
			}
			s = s[:len(s)-1]
		}
	}
	return s
}

// GeneratePadding generates a padding value using method and target byte length.
func GeneratePadding(method PaddingMethod, length int) string {
	if length <= 0 {
		return ""
	}
	if method == PaddingMethodTokenish {
		if v := GenerateTokenishPaddingBase62(length); v != "" {
			return v
		}
	}
	return strings.Repeat("X", length)
}

// ApplyToRequest attaches padding to req according to placement and method.
func ApplyToRequest(req *http.Request, placement PlacementConfig, method PaddingMethod, length int) {
	if req == nil || length <= 0 {
		return
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	val := GeneratePadding(method, length)
	key := placement.Key
	if key == "" {
		key = DefaultPaddingKey
	}
	switch placement.Placement {
	case PlacementHeader:
		hdr := placement.Header
		if hdr == "" {
			hdr = DefaultPaddingHeader
		}
		req.Header.Set(hdr, val)
	case PlacementQueryInHeader:
		hdr := placement.Header
		if hdr == "" {
			hdr = "Referer"
		}
		raw := placement.RawURL
		if raw == "" && req.URL != nil {
			raw = req.URL.String()
		}
		u, err := url.Parse(raw)
		if err != nil || u == nil {
			return
		}
		u.RawQuery = key + "=" + val
		req.Header.Set(hdr, u.String())
	case PlacementCookie:
		req.AddCookie(&http.Cookie{Name: key, Value: val, Path: "/"})
	default:
		if req.URL != nil {
			q := req.URL.Query()
			q.Set(key, val)
			req.URL.RawQuery = q.Encode()
		}
	}
}

// ApplyToResponse attaches an X-Padding header (or cookie) to a tunnel response.
func ApplyToResponse(w http.ResponseWriter, r RangeConfig, method PaddingMethod) {
	if w == nil {
		return
	}
	if r.To <= 0 {
		r = DefaultPaddingRange
	}
	val := GeneratePadding(method, int(r.Rand()))
	if val != "" {
		w.Header().Set(DefaultPaddingHeader, val)
	}
}

// ExtractFromRequest locates padding from Referer query, X-Padding header,
// padding cookie, or URL query parameter.
func ExtractFromRequest(req *http.Request) (value string, placement string) {
	if req == nil {
		return "", ""
	}
	if ref := req.Header.Get("Referer"); ref != "" {
		if u, err := url.Parse(ref); err == nil {
			if v := u.Query().Get(DefaultPaddingKey); v != "" {
				return v, PlacementQueryInHeader
			}
		}
	}
	if v := req.URL.Query().Get(DefaultPaddingKey); v != "" {
		return v, PlacementQuery
	}
	if v := req.Header.Get(DefaultPaddingHeader); v != "" {
		return v, PlacementHeader
	}
	if c, err := req.Cookie(DefaultPaddingKey); err == nil && c.Value != "" {
		return c.Value, PlacementCookie
	}
	return "", ""
}

// IsPaddingValid checks that paddingValue fits within r using either HPACK
// Huffman length (tokenish) or raw length (repeat-x). Accepts either scheme
// when method is empty so servers tolerate both repeat-x and tokenish clients.
func IsPaddingValid(paddingValue string, r RangeConfig, method PaddingMethod) bool {
	if paddingValue == "" {
		return false
	}
	if r.To <= 0 {
		r = DefaultPaddingRange
	}
	rawLen := int32(len(paddingValue))
	huffLen := int32(hpack.HuffmanEncodeLength(paddingValue))
	checkRaw := func() bool {
		return rawLen >= r.From && rawLen <= r.To
	}
	checkHuff := func() bool {
		lo := r.From - validationTolerance
		if lo < 0 {
			lo = 0
		}
		hi := r.To + validationTolerance
		return huffLen >= lo && huffLen <= hi
	}
	switch method {
	case PaddingMethodRepeatX:
		return checkRaw()
	case PaddingMethodTokenish:
		return checkHuff()
	default:
		return checkHuff() || checkRaw()
	}
}
