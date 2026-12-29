# Upstream Provenance (`internal/xtls`)

This directory holds the extracted, customized XTLS transport primitives used
by Rift's `vision` and `xhttp` carriers (Model B integration — no full
`xray-core`, no `protobuf`, no `grpc` runtime dependency).

All `.go` files inside `internal/xtls/` are licensed under **MPL-2.0**
(see `../../THIRD_PARTY_LICENSES/MPL-2.0.txt` and `../../NOTICE`).

## Pinned Upstream Versions

| Component | Upstream Repository | Version / Commit |
|---|---|---|
| REALITY server library | `github.com/XTLS/REALITY` | `4bb46b2afd8b4f1f082fbaccae34fd3c7a3f8973` (2026-11-08) |
| REALITY client handshake & XHTTP primitives | `github.com/XTLS/Xray-core` | `v26.12.22` |

## File Mapping

- `internal/xtls/reality/keys.go` — Rift PSK-to-X25519/ShortID HKDF derivation and cover `ServerNames` helper.
- `internal/xtls/reality/client.go` — Adapted from `Xray-core/transport/internet/reality/reality.go` (`UClient` + `VerifyPeerCertificate`, without `unsafe.Pointer`/`reflect` or SpiderX background crawler; enforces `X25519MLKEM768` preset compatibility with `XTLS/REALITY`).
- `internal/xtls/reality/server.go` — Wraps `github.com/xtls/reality` `Server()` with `CloseWritePrefixConn` and fast bounded `EnsurePostHandshakeDetected` (800 ms read deadline instead of upstream's 5 s stall).
- `internal/xtls/xhttp/xpadding.go` — Adapted from `Xray-core/transport/internet/splithttp/xpadding.go` (`tokenish` base62 Huffman-calibrated padding and `repeat-x`, request/response placement and extraction).
- `internal/xtls/xhttp/upload_queue.go` — Adapted from `Xray-core/transport/internet/splithttp/upload_queue.go` (heap-based `seq` reordering for `packet-up` plus streaming `Reader` mode for `stream-up`).
- `internal/xtls/xhttp/xmux.go` — Adapted from `Xray-core/transport/internet/splithttp/mux.go` (thread-safe `XmuxManager` with connection/concurrency caps, `HMaxRequestTimes`, `HMaxReusableSecs`, and graceful drain).
- `internal/xtls/xhttp/packet_pipe.go` — Rift coalescing bounded pipe replacing `xray-core/common/pipe` for low-latency interactive writes and batched bulk `packet-up` POST chunks.

## Syncing Upstream Changes

1. Compare `XTLS/REALITY` commits against `4bb46b2afd8b4f1f082fbaccae34fd3c7a3f8973` and update `go.mod` when updating the server library.
2. Diff `Xray-core/transport/internet/reality/reality.go` and `splithttp/{xpadding,upload_queue,mux}.go` against `v26.12.22` and port relevant wire/anti-DPI updates into the files above.
3. Re-run `go test -race -count=1 ./internal/xtls/...` and `go test -count=1 -run 'TestVision|TestXHTTP' ./rift/`.
