<p align="center">
  <img src="assets/banner.png" alt="Rift — Spatial Multi-Transport Tunnel Engine" width="100%">
</p>

<h1 align="center">Rift</h1>

<p align="center">
  <strong>Fast, single-daemon multi-transport tunnel engine with a bilingual spatial web panel &amp; Bento CLI.</strong>
</p>

<p align="center">
  <a href="https://github.com/kariztun/rift/releases/tag/v1.0.0"><img src="https://img.shields.io/badge/release-v1.0.0-8b7cff" alt="Release v1.0.0"></a>
  <a href="https://github.com/kariztun/rift/actions/workflows/ci.yml"><img src="https://github.com/kariztun/rift/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/go-1.27-38bdf8" alt="Go 1.27">
  <img src="https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-1e293b" alt="Linux amd64 | arm64">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-34d399" alt="License: MIT"></a>
</p>

<p align="center">
  <strong>English</strong> · <a href="README.fa.md">فارسی</a>
</p>

---

## Highlights

- **Single-Daemon Go Architecture** — Supervises all tunnels in one lightweight process (`riftd.service` + `/run/rift/daemon.sock`) with optional per-unit mode (`rift@.service`), shipping as `rift` and `rprobe` under `/etc/rift`.
- **Extended Anti-DPI Transports** — Adds `stealth`, `sudoku`, `xhttp` (Xray-core v26.12.22 `packet-up` / `stream-up` / `stream-one` + `xmux` + tokenish `x_padding`), `vision` (authentic XTLS REALITY X25519 + Vision splash padding), and `chameleon` alongside standard TCP/TLS/WS/H2/gRPC/UDP/ICMP, kernel shaped carriers, and multi-leg bonding (`balanced`, `adaptive`, `active-backup`, `replicate`).
- **Bilingual Obsidian Spatial Web Panel (EN LTR + FA RTL)** — Offline `Natural Earth 110m` 3D vector globe with crisp country borders and animated tunnel conduits, offline `Vazirmatn` Persian font, Dark/Light themes, non-blocking Safe Delete (Persian/Arabic digit normalization + `Enter` submit), and offline-safe TOTP 2FA with `409 lastlink` retry grace.
- **Bento Split-Pane CLI** — Lightweight architectural `RIFT` wordmark, instant startup (zero splash delay), equal-height `COMMANDS` / `LIVE TUNNELS` split cockpit, Electric Violet → Sky Cyan gradient sparklines, and framed Bento tables.
- **Auto-Enabled HTTP Web Panel Setup** — Fresh installs automatically launch the web panel over HTTP on your server's IP and a random free port, prompt for username & password (masked with `•`), auto-generate **7-character** credentials when left blank, and display only the generated fields alongside the URL.
- **Update-Over-Tunnel Fallback & Signed Releases** — `rift update --via-tunnel [NAME]` falls back from Direct → Mirrors → Live Tunnels. Every release binary, `install.sh`, and offline installer is SHA-256 listed and **RSA-3072 signed**.

---

## Screenshots

| Web Panel — Overview (EN) | Web Panel — Tunnels (FA RTL) |
| :---: | :---: |
| ![Web Panel Overview](assets/screenshots/panel-overview.png) | ![Web Panel Tunnels FA](assets/screenshots/panel-tunnels-fa.png) |
| **CLI — Bento Split-Pane Cockpit** | **Installer — Auto HTTP Panel & 7-char Setup** |
| ![Rift Bento CLI Cockpit](assets/screenshots/cli-cockpit.png) | ![Rift Installer Setup](assets/screenshots/cli-install.png) |

<details>
<summary><strong>More Web Panel Screenshots (Servers &amp; Traffic)</strong></summary>

<br>

| Servers Bento Grid | Traffic &amp; Benchmarks |
| :---: | :---: |
| ![Servers Grid](assets/screenshots/panel-servers.png) | ![Traffic Analytics](assets/screenshots/panel-traffic.png) |

</details>

---

## Quick Install

### Online Install (recommended)

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/kariztun/rift/main/install.sh)
```

On a fresh install, Rift installs both `rift` and `rprobe`, configures `riftd.service`, applies kernel tuning (`bbr`, `fq`, 64 MB buffers), and automatically starts the **HTTP Web Panel** on a random free port (`20000–60000`):

- Prompts for **username**, then **password** (hidden with `•`).
- Pressing **Enter** on either field auto-generates a **7-character** value.
- Only auto-generated credentials are printed in the final panel box alongside the URL.
- Set `RIFT_PANEL=0` to skip auto-enabling the panel, or `RIFT_PANEL_DOMAIN=panel.example.com` for HTTPS with Let's Encrypt.

### Offline Installers (`amd64` / `arm64`)

Self-extracting installers bundle `rift` + `rprobe` with full fresh-install systemd setup, orphaned-config adoption (`rift start-all`), and rollback support:

```bash
# Fresh install or upgrade (single-daemon default)
sudo bash rift-v1.0.0-installer-amd64.sh

# Keep per-unit mode (do not auto-enable riftd.service)
sudo bash rift-v1.0.0-installer-amd64.sh --per-unit

# Roll back to previous binary backup
sudo bash rift-v1.0.0-installer-amd64.sh --rollback
```

Build them locally anytime (along with signed `SHA256SUMS` and `SHA256SUMS.sig`):

```bash
RIFT_SIGN_KEY=/path/to/rift-release-signing.pem sh build.sh
```

---

## Transports

| Category | Carriers |
| :--- | :--- |
| **Standard &amp; CDN** | `tcp`, `tls`, `ws`, `wss`, `h2`, `h2c`, `grpc`, `udp`, `udp-hop`, `icmp`, `gre`, `ipip`, `gre-tcp`, `ipip-tcp` |
| **Extended Anti-DPI** | `stealth`, `sudoku`, `xhttp` (Xray `packet-up`/`stream-up`/`stream-one`, `xmux`, `x_padding`), `vision` (authentic XTLS REALITY X25519 + cover SNI), `chameleon` |
| **Raw Shaped (Linux root)** | `sit`, `6to4`, `xfrm-ipsec`, `etherip`, `l2tpv3` |
| **UDP Shaped** | `fou-gre`, `gue-ipip`, `vxlan`, `geneve`, `dnscrypt-udp`, `ntp-direct`, `openvpn-dco`, `srtp-direct` |
| **Bonding Modes** | `balanced`, `adaptive`, `active-backup`, `replicate`, plus split `down`/`up` carrier pairing |

---

## Essential Commands

| Command | Description |
| :--- | :--- |
| `rift` | Open the Bento Split-Pane CLI cockpit |
| `rift kharej` / `rift iran` | Create an exit or entry tunnel (generates/consumes `rift1:` token) |
| `rift status` | One-line live summary of all tunnels |
| `rift panel on [--http \| --https] [--domain NAME]` | Enable the web panel (default: HTTP on server IP + random port) |
| `rift panel url \| reset \| 2fa \| 2fa-reset \| off` | Inspect URL, reset password, manage 2FA, or stop the panel |
| `rift daemon status \| enable \| disable \| restart` | Manage single-daemon supervisor (`riftd.service`) |
| `rift update [--via-tunnel [NAME]]` | Update via Direct → Mirrors → Live Tunnels fallback |
| `rift rollback` | Revert to the previous binary (`rift.prev`) |

---

## Security &amp; Integrity

- Release assets, `install.sh`, and offline installers are verified against Rift's pinned **RSA-3072** public key embedded in `install.sh`, `cmd/rift/mgr/ops.go`, and `cmd/rift/scepter_ops.go`.
- Config directories (`/etc/rift`) use mode `0700`, key/token/panel files use `0600`, systemd units run hardened (`NoNewPrivileges`, strict filesystem, minimal capabilities), and HTTP/HTTPS session cookies match protocol transport (`HttpOnly`, `SameSite=Strict`).
- See [SECURITY.md](SECURITY.md) for the full threat model, operator checklist, and reporting guidelines.

---

## Credits &amp; License

Released under the [MIT License](LICENSE). Third-party MPL-2.0 components under `internal/xtls/` and `github.com/xtls/reality` (adapted from Project X `XTLS/REALITY` and `XTLS/Xray-core`) are documented in [NOTICE](NOTICE) and [internal/xtls/UPSTREAM.md](internal/xtls/UPSTREAM.md).

> Based on [WatTunnel](https://github.com/JohnWatsoon/WatTunnel) (MIT License), refactored and extended by [KarizTun](https://github.com/kariztun).

---

## Support / Donate

If Rift is useful to you, you can support its development:

| Asset | Network | Address |
| :--- | :--- | :--- |
| **USDT** | BEP20 | `0xfe6734aa8679e9b0baca3e0c4b366027eba1d6e3` |
| **TRX** | TRC20 | `TS2M1YmnyYVYRAwHm8cbJaqYVoqhUovjQZ` |
| **LTC** | Litecoin | `ltc1qta9cars9qspemf8xsswj4k0gkfas03z77knj39` |
| **BNB** | BEP20 | `0xfe6734aa8679e9b0baca3e0c4b366027eba1d6e3` |
