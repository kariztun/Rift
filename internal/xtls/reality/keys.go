// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Rift-specific key derivation and ServerNames helpers for XTLS REALITY.

package reality

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"net"
	"strings"
)

const pskSalt = "rift-xtls-reality-v1"

// ErrEmptyPSK is returned when an empty pre-shared key is supplied.
var ErrEmptyPSK = errors.New("reality: empty PSK")

// DeriveKeysFromPSK deterministically derives an X25519 server private key,
// its 32-byte public key, and an 8-byte ShortID from a Rift tunnel PSK.
// This keeps existing rift1: tokens compatible with authentic XTLS REALITY
// without needing a separate key field on the wire.
func DeriveKeysFromPSK(psk []byte) (priv *ecdh.PrivateKey, pub []byte, shortID [8]byte, err error) {
	if len(psk) == 0 {
		return nil, nil, shortID, ErrEmptyPSK
	}
	seed, err := hkdf.Key(sha256.New, psk, []byte(pskSalt), "x25519-priv", 32)
	if err != nil {
		return nil, nil, shortID, err
	}
	priv, err = ecdh.X25519().NewPrivateKey(seed)
	if err != nil {
		return nil, nil, shortID, err
	}
	sidBytes, err := hkdf.Key(sha256.New, psk, []byte(pskSalt), "short-id", 8)
	if err != nil {
		return nil, nil, shortID, err
	}
	copy(shortID[:], sidBytes)
	return priv, priv.PublicKey().Bytes(), shortID, nil
}

func extractHostname(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.Trim(s, "[]")
	s = strings.ToLower(strings.TrimSuffix(s, "."))
	if s == "" || net.ParseIP(s) != nil {
		return ""
	}
	return s
}

// ServerNamesFor builds the allowed REALITY ServerName set from the cover
// address and configured SNI, falling back to defaultSNI if neither contains
// a non-IP hostname.
func ServerNamesFor(coverAddr, sni, defaultSNI string) map[string]bool {
	names := make(map[string]bool, 2)
	if h := extractHostname(sni); h != "" {
		names[h] = true
	}
	if h := extractHostname(coverAddr); h != "" {
		names[h] = true
	}
	if len(names) == 0 {
		if h := extractHostname(defaultSNI); h != "" {
			names[h] = true
		}
	}
	return names
}
