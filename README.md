# Rift

[![Release](https://img.shields.io/badge/release-v1.0.0-8b7cff)](https://github.com/kariztun/rift/releases/tag/v1.0.0)
[![CI](https://github.com/kariztun/rift/actions/workflows/ci.yml/badge.svg)](https://github.com/kariztun/rift/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-34d399)](LICENSE)

A fast, single-daemon reverse/direct multi-transport tunnel engine with a **bilingual (English LTR + Persian RTL) spatial web panel**, live 3D Earth route map, paired exit-server management, and update-over-tunnel fallback.

> Based on [WatTunnel](https://github.com/JohnWatsoon/WatTunnel) (MIT License), refactored and extended by [KarizTun](https://github.com/kariztun).

## Highlights

- **Independent CLI & Daemon:** `rift`, `rprobe`, `/etc/rift`, `/run/rift`, `riftd.service`, `rift@.service`, `rift-panel.service`.
- **Extended Transports:** `tcp`, `tls`, `ws`, `wss`, `h2`, `h2c`, `grpc`, `udp`, `udp-hop`, `icmp`, `stealth`, `sudoku`, `xhttp`, `vision` (REALITY TLS 1.3 + cover SNI), `chameleon`, kernel shaped carriers, and multi-leg bonding (balanced / adaptive / active-backup / replicate).
- **Spatial Glassmorphism Web Panel (EN + FA RTL):**
  - Interactive 3D vector Earth globe (`Natural Earth 110m`, bundled offline) with crisp white country borders and multi-layer animated tunnel conduits.
  - Bilingual English / Persian (`Vazirmatn` bundled offline) with proper RTL mirroring and LTR isolation for IPs, ports, and metrics.
  - Non-blocking Safe Delete with Persian/Arabic digit normalization, up-front last-link warning, and `Enter` submit.
  - Offline-safe 2FA TOTP verification (accepts Persian/Arabic digits and spaces) and `409 lastlink` retry grace.
- **Update-Over-Tunnel Fallback:** `Direct -> Mirrors -> Live Tunnels` (`rift update --via-tunnel [NAME]`).

## Quick Install (Offline Installer)

```bash
bash rift-v1.0.0-installer-amd64.sh
# Roll back to previous binary if needed:
bash rift-v1.0.0-installer-amd64.sh --rollback
```

## License

MIT — see [LICENSE](LICENSE). Upstream credit: [WatTunnel](https://github.com/JohnWatsoon/WatTunnel).
