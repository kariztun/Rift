#!/bin/sh
# Build a self-extracting, LF-only offline installer for Rift (rift + rprobe) on linux/amd64 or linux/arm64.
# Usage: sh scripts/make-offline-installer.sh <version> <arch> <rift_bin> <rprobe_bin> <out_sh>
# Writes <out_sh> (mode 0755) and <out_sh>.sha256, and verifies LF-only, bash -n, and payload round-trip SHA-256.
set -eu

if [ "$#" -ne 5 ]; then
  echo "Usage: sh $0 <version> <arch> <rift_bin> <rprobe_bin> <out_sh>" >&2
  exit 1
fi

VERSION=$1
ARCH=$2
RIFT_BIN=$3
RPROBE_BIN=$4
OUT_SH=$5

case "$ARCH" in
  amd64|arm64) ;;
  *)
    echo "ERROR: unsupported arch '$ARCH' (expected amd64 or arm64)" >&2
    exit 1
    ;;
esac

[ -f "$RIFT_BIN" ] || { echo "ERROR: missing rift binary: $RIFT_BIN" >&2; exit 1; }
[ -f "$RPROBE_BIN" ] || { echo "ERROR: missing rprobe binary: $RPROBE_BIN" >&2; exit 1; }

file_sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "ERROR: sha256sum or shasum is required" >&2
    exit 1
  fi
}

b64_encode() {
  if base64 -w 76 "$1" >/dev/null 2>&1; then
    base64 -w 76 "$1" | tr -d '\r'
  elif base64 -b 76 -i "$1" >/dev/null 2>&1; then
    base64 -b 76 -i "$1" | tr -d '\r'
  else
    base64 < "$1" | tr -d '\r'
  fi
}

TMPDIR=$(mktemp -d)
cleanup() {
  rm -rf "$TMPDIR"
}
trap cleanup EXIT

OUT_DIR=$(dirname "$OUT_SH")
mkdir -p "$OUT_DIR"

cp "$RIFT_BIN" "$TMPDIR/rift-linux-$ARCH"
cp "$RPROBE_BIN" "$TMPDIR/rift-rprobe-linux-$ARCH"
chmod 0755 "$TMPDIR/rift-linux-$ARCH" "$TMPDIR/rift-rprobe-linux-$ARCH"

RIFT_SHA=$(file_sha256 "$TMPDIR/rift-linux-$ARCH")
RPROBE_SHA=$(file_sha256 "$TMPDIR/rift-rprobe-linux-$ARCH")

GZIP=-9 tar -czf "$TMPDIR/payload.tar.gz" -C "$TMPDIR" "rift-linux-$ARCH" "rift-rprobe-linux-$ARCH"
TAR_SHA=$(file_sha256 "$TMPDIR/payload.tar.gz")

OUT_TMP="${OUT_SH}.tmp"
rm -f "$OUT_TMP"

cat >"$TMPDIR/header.tmpl" <<'HEADEREOF'
#!/usr/bin/env bash
if [ -z "${BASH_VERSION:-}" ]; then exec bash "$0" "$@"; fi
set -euo pipefail

# Rift __VERSION__ offline installer for linux/__ARCH__
# Installs: /usr/local/bin/rift, /usr/local/bin/rprobe, /usr/local/bin/rift-manager -> /usr/local/bin/rift,
#           /etc/systemd/system/riftd.service, /etc/systemd/system/rift@.service, /etc/rift/, /run/rift/
#
# Usage:
#   sudo bash rift-v__VERSION__-installer-__ARCH__.sh             # install/upgrade Rift __VERSION__ (single-daemon default)
#   sudo bash rift-v__VERSION__-installer-__ARCH__.sh --per-unit  # do not auto-enable riftd.service on fresh install
#   sudo bash rift-v__VERSION__-installer-__ARCH__.sh --rollback  # restore previous binary backup

VERSION="__VERSION__"
EXPECTED_ARCH="__ARCH__"
EXPECTED_TAR_SHA256="__EXPECTED_TAR_SHA256__"
EXPECTED_RIFT_SHA256="__EXPECTED_RIFT_SHA256__"
EXPECTED_RPROBE_SHA256="__EXPECTED_RPROBE_SHA256__"

TARGET="/usr/local/bin/rift"
BACKUP="/usr/local/bin/rift.bak"
PREV="/usr/local/bin/rift.prev"
RPROBE_TARGET="/usr/local/bin/rprobe"
RPROBE_BACKUP="/usr/local/bin/rprobe.bak"
RPROBE_PREV="/usr/local/bin/rprobe.prev"
MGR="/usr/local/bin/rift-manager"
CONF="/etc/rift"
RUN="/run/rift"
SOCK="$RUN/daemon.sock"
UNIT="/etc/systemd/system/rift@.service"
DAEMON_UNIT="/etc/systemd/system/riftd.service"

ACTION="install"
PER_UNIT=0
for arg in "$@"; do
  case "$arg" in
    --rollback) ACTION="rollback" ;;
    --per-unit) PER_UNIT=1 ;;
    -h|--help)
      echo "Usage: sudo bash $0 [--per-unit | --rollback]"
      exit 0
      ;;
    *)
      echo "ERROR: Unknown option: $arg (use --per-unit or --rollback)." >&2
      exit 1
      ;;
  esac
done

if [ "$(uname -s)" != "Linux" ]; then
  echo "ERROR: This installer is for Linux servers." >&2
  exit 1
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "ERROR: Please run as root (sudo bash $0)." >&2
  exit 1
fi

for cmd in awk base64 tar sha256sum mktemp; do
  command -v "$cmd" >/dev/null 2>&1 || { echo "ERROR: Missing required tool: $cmd" >&2; exit 1; }
done

mkdir -p /usr/local/bin

is_container_host() {
  [ -f /.dockerenv ] || [ -f /run/.containerenv ] || [ -f /proc/user_beancounters ] && return 0
  command -v systemd-detect-virt >/dev/null 2>&1 && systemd-detect-virt --container -q 2>/dev/null && return 0
  [ ! -w /proc/sys/net/ipv4/tcp_congestion_control ] && return 0
  return 1
}

write_units() {
  mkdir -p "$CONF" && chmod 700 "$CONF"
  mkdir -p "$RUN" && chmod 755 "$RUN"
  cat >"$UNIT" <<'UNITEOF'
[Unit]
Description=Rift Anti-Censorship Tunnel (%i)
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=/usr/local/bin/rift -config /etc/rift/%i.yml
Restart=always
RestartSec=2
LimitNOFILE=1048576
LimitMEMLOCK=infinity
AmbientCapabilities=CAP_NET_RAW CAP_NET_ADMIN CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_RAW CAP_NET_ADMIN CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_PACKET AF_NETLINK AF_UNIX
RestrictNamespaces=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
RuntimeDirectory=rift
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
ReadWritePaths=/etc/rift /run/rift
ExecStartPre=+-/usr/bin/touch /run/xtables.lock
ReadWritePaths=-/run/xtables.lock

[Install]
WantedBy=multi-user.target
UNITEOF
  chmod 644 "$UNIT"

  cat >"$DAEMON_UNIT" <<'DAEMONEOF'
[Unit]
Description=Rift Single-Daemon Multi-Tunnel Supervisor (rift)
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=/usr/local/bin/rift -daemon -conf-dir /etc/rift -run-dir /run/rift -sock /run/rift/daemon.sock
ExecReload=/bin/kill -HUP $MAINPID
Restart=always
RestartSec=2
LimitNOFILE=1048576
LimitMEMLOCK=infinity
AmbientCapabilities=CAP_NET_RAW CAP_NET_ADMIN CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_RAW CAP_NET_ADMIN CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_PACKET AF_NETLINK AF_UNIX
RestrictNamespaces=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
RuntimeDirectory=rift
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
ReadWritePaths=/etc/rift /run/rift
ExecStartPre=+-/usr/bin/touch /run/xtables.lock
ReadWritePaths=-/run/xtables.lock

[Install]
WantedBy=multi-user.target
DAEMONEOF
  chmod 644 "$DAEMON_UNIT"

  for uf in /etc/systemd/system/rift-heal.service /etc/systemd/system/rift-bondretest-*.service; do
    if [ -f "$uf" ] && grep -q '/usr/local/bin/rift-manager' "$uf" 2>/dev/null; then
      sed -i "s|/usr/local/bin/rift-manager|$TARGET|g" "$uf"
    fi
  done

  if command -v systemctl >/dev/null 2>&1; then
    if ! systemctl daemon-reload; then
      echo "ERROR: systemctl daemon-reload failed." >&2
      exit 1
    fi
  fi
}

wait_for_daemon_sock() {
  local i=0
  while [ "$i" -lt 30 ]; do
    if [ -S "$SOCK" ]; then
      return 0
    fi
    sleep 0.1
    i=$((i + 1))
  done
  return 1
}

adopt_orphaned_configs() {
  if [ -f "$CONF/.daemon-enabled" ]; then
    return 0
  fi
  if ls "$CONF"/*.yml >/dev/null 2>&1; then
    echo "Adopting and starting existing tunnel config(s) under riftd.service..."
    if ! "$TARGET" start-all; then
      echo "WARNING: some existing tunnel config(s) failed to start; run 'rift start-all' or check 'rift daemon status'." >&2
    fi
  fi
}

restart_services_note() {
  local label="$1"
  local is_install="${2:-0}"
  if ! command -v systemctl >/dev/null 2>&1; then
    echo "Done. Existing $CONF configs were preserved."
    return 0
  fi
  if systemctl is-active --quiet rift-panel.service; then
    echo "Restarting rift-panel.service (tunnels are unaffected)..."
    systemctl restart rift-panel.service || echo "WARNING: could not restart rift-panel.service" >&2
  fi
  if systemctl is-active --quiet riftd.service; then
    echo "Restarting riftd.service..."
    systemctl restart riftd.service
    if ! systemctl is-active --quiet riftd.service || ! wait_for_daemon_sock; then
      echo "ERROR: riftd.service failed to become ready after restart." >&2
      journalctl -u riftd.service -n 20 --no-pager >&2 || true
      exit 1
    fi
    echo "riftd.service restarted."
  elif systemctl list-units --type=service --state=running 'rift@*.service' --no-legend 2>/dev/null | grep -q 'rift@'; then
    echo "NOTE: Per-unit tunnels (rift@*) are running. Restart them when ready (from panel or 'r' in TUI) to load $label."
  elif [ "$is_install" = "1" ] && [ "$PER_UNIT" = "0" ]; then
    echo "Enabling and starting riftd.service..."
    if ! systemctl enable --now riftd.service; then
      echo "ERROR: Failed to enable/start riftd.service." >&2
      journalctl -u riftd.service -n 20 --no-pager >&2 || true
      exit 1
    fi
    if ! systemctl is-active --quiet riftd.service || ! wait_for_daemon_sock; then
      echo "ERROR: riftd.service did not create $SOCK in time." >&2
      journalctl -u riftd.service -n 20 --no-pager >&2 || true
      exit 1
    fi
    adopt_orphaned_configs
    if [ ! -f "$CONF/.boost-off" ] && ! is_container_host; then
      "$TARGET" boost auto >/dev/null 2>&1 || true
    fi
    if [ ! -f "$CONF/panel.conf" ] && [ "${RIFT_PANEL:-1}" != "0" ]; then
      if [ -t 0 ] && [ -t 1 ] && [ "${RIFT_YES:-0}" != "1" ]; then
        "$TARGET" panel on --http --setup || echo "WARNING: Web panel could not start (run 'rift panel on')." >&2
      elif [ -t 1 ] && [ -r /dev/tty ] && [ "${RIFT_YES:-0}" != "1" ]; then
        "$TARGET" panel on --http --setup </dev/tty || echo "WARNING: Web panel could not start (run 'rift panel on')." >&2
      else
        NONINTERACTIVE=1 "$TARGET" panel on --http --setup || echo "WARNING: Web panel could not start (run 'rift panel on')." >&2
      fi
    fi
    echo "Rift $label installed and riftd.service is active. Run 'rift' to open the manager."
  elif [ "$is_install" = "1" ]; then
    if [ ! -f "$CONF/.boost-off" ] && ! is_container_host; then
      "$TARGET" boost auto >/dev/null 2>&1 || true
    fi
    if [ ! -f "$CONF/panel.conf" ] && [ "${RIFT_PANEL:-1}" != "0" ]; then
      if [ -t 0 ] && [ -t 1 ] && [ "${RIFT_YES:-0}" != "1" ]; then
        "$TARGET" panel on --http --setup || echo "WARNING: Web panel could not start (run 'rift panel on')." >&2
      elif [ -t 1 ] && [ -r /dev/tty ] && [ "${RIFT_YES:-0}" != "1" ]; then
        "$TARGET" panel on --http --setup </dev/tty || echo "WARNING: Web panel could not start (run 'rift panel on')." >&2
      else
        NONINTERACTIVE=1 "$TARGET" panel on --http --setup || echo "WARNING: Web panel could not start (run 'rift panel on')." >&2
      fi
    fi
    echo "Rift $label installed (per-unit mode; rift@.service ready). Run 'rift' to open the manager."
  else
    echo "Done. Existing $CONF configs were preserved."
  fi
}

if [ "$ACTION" = "rollback" ]; then
  SRC=""
  if [ -f "$PREV" ]; then
    SRC="$PREV"
  elif [ -f "$BACKUP" ]; then
    SRC="$BACKUP"
  else
    echo "ERROR: No backup found at $PREV or $BACKUP." >&2
    exit 1
  fi
  SRC_VER="$("$SRC" -version 2>/dev/null || echo unknown)"
  echo "Rolling back rift to $SRC ($SRC_VER)..."
  TMPBIN="$(mktemp /usr/local/bin/.rift-rb.XXXXXX)"
  trap 'rm -f "$TMPBIN"' EXIT
  cp -pf "$SRC" "$TMPBIN"
  chmod 0755 "$TMPBIN"
  mv -f "$TMPBIN" "$TARGET"
  trap - EXIT
  ln -sf "$TARGET" "$MGR"
  echo -n "Restored version: "
  "$TARGET" -version

  RSRC=""
  if [ -f "$RPROBE_PREV" ]; then
    RSRC="$RPROBE_PREV"
  elif [ -f "$RPROBE_BACKUP" ]; then
    RSRC="$RPROBE_BACKUP"
  fi
  if [ -n "$RSRC" ]; then
    TMPRP="$(mktemp /usr/local/bin/.rprobe-rb.XXXXXX)"
    trap 'rm -f "$TMPRP"' EXIT
    cp -pf "$RSRC" "$TMPRP"
    chmod 0755 "$TMPRP"
    mv -f "$TMPRP" "$RPROBE_TARGET"
    trap - EXIT
    echo "Restored rprobe from $RSRC"
  fi
  restart_services_note "$SRC_VER" 0
  exit 0
fi

RAW_ARCH="$(uname -m)"
case "$EXPECTED_ARCH:$RAW_ARCH" in
  amd64:x86_64|amd64:amd64|arm64:aarch64|arm64:arm64) ;;
  *)
    echo "ERROR: This installer is for linux/$EXPECTED_ARCH (detected: $RAW_ARCH)." >&2
    exit 1
    ;;
esac

WORKDIR="$(mktemp -d)"
trap 'rm -rf "$WORKDIR"' EXIT

echo "Extracting Rift $VERSION binaries (rift + rprobe)..."
awk '/^__PAYLOAD_BELOW__$/{flag=1; next} flag' "$0" | base64 -d > "$WORKDIR/payload.tar.gz"

ACTUAL_TAR_SHA256="$(sha256sum "$WORKDIR/payload.tar.gz" | awk '{print $1}')"
if [ "$ACTUAL_TAR_SHA256" != "$EXPECTED_TAR_SHA256" ]; then
  echo "ERROR: Payload archive SHA256 mismatch (expected $EXPECTED_TAR_SHA256, got $ACTUAL_TAR_SHA256)." >&2
  exit 1
fi

tar -xzf "$WORKDIR/payload.tar.gz" -C "$WORKDIR"
RIFT_SRC="$WORKDIR/rift-linux-$EXPECTED_ARCH"
RPROBE_SRC="$WORKDIR/rift-rprobe-linux-$EXPECTED_ARCH"

ACTUAL_RIFT_SHA256="$(sha256sum "$RIFT_SRC" | awk '{print $1}')"
if [ "$ACTUAL_RIFT_SHA256" != "$EXPECTED_RIFT_SHA256" ]; then
  echo "ERROR: rift SHA256 mismatch (expected $EXPECTED_RIFT_SHA256, got $ACTUAL_RIFT_SHA256)." >&2
  exit 1
fi

ACTUAL_RPROBE_SHA256="$(sha256sum "$RPROBE_SRC" | awk '{print $1}')"
if [ "$ACTUAL_RPROBE_SHA256" != "$EXPECTED_RPROBE_SHA256" ]; then
  echo "ERROR: rprobe SHA256 mismatch (expected $EXPECTED_RPROBE_SHA256, got $ACTUAL_RPROBE_SHA256)." >&2
  exit 1
fi

chmod 0755 "$RIFT_SRC" "$RPROBE_SRC"

if [ -f "$TARGET" ]; then
  cp -pf "$TARGET" "$BACKUP"
  CUR_VER="$("$TARGET" -version 2>/dev/null | awk '{print $2; exit}' || true)"
  if [ -n "$CUR_VER" ] && [ "$CUR_VER" != "$VERSION" ]; then
    cp -pf "$TARGET" "$PREV"
    echo "Saved previous rift ($CUR_VER) to $PREV (use --rollback to restore)"
  fi
fi

if [ -f "$RPROBE_TARGET" ]; then
  cp -pf "$RPROBE_TARGET" "$RPROBE_BACKUP"
  cp -pf "$RPROBE_TARGET" "$RPROBE_PREV"
fi

TMP_RIFT="$(mktemp /usr/local/bin/.rift-new.XXXXXX)"
TMP_RPROBE="$(mktemp /usr/local/bin/.rprobe-new.XXXXXX)"
cp -pf "$RIFT_SRC" "$TMP_RIFT"
cp -pf "$RPROBE_SRC" "$TMP_RPROBE"
chmod 0755 "$TMP_RIFT" "$TMP_RPROBE"
mv -f "$TMP_RIFT" "$TARGET"
mv -f "$TMP_RPROBE" "$RPROBE_TARGET"
ln -sf "$TARGET" "$MGR"

if command -v setcap >/dev/null 2>&1; then
  setcap -r "$TARGET" 2>/dev/null || true
  setcap -r "$RPROBE_TARGET" 2>/dev/null || true
fi

write_units

echo -n "Installed version: "
"$TARGET" -version
restart_services_note "$VERSION" 1

exit 0
__PAYLOAD_BELOW__
HEADEREOF

sed \
  -e "s|__VERSION__|$VERSION|g" \
  -e "s|__ARCH__|$ARCH|g" \
  -e "s|__EXPECTED_TAR_SHA256__|$TAR_SHA|g" \
  -e "s|__EXPECTED_RIFT_SHA256__|$RIFT_SHA|g" \
  -e "s|__EXPECTED_RPROBE_SHA256__|$RPROBE_SHA|g" \
  "$TMPDIR/header.tmpl" > "$OUT_TMP"

b64_encode "$TMPDIR/payload.tar.gz" >> "$OUT_TMP"
chmod 0755 "$OUT_TMP"

# Self-verify: LF-only, valid bash syntax, and payload round-trip SHA-256.
CR_COUNT=$(tr -cd '\r' < "$OUT_TMP" | wc -c | awk '{print $1}')
if [ "$CR_COUNT" -ne 0 ]; then
  echo "ERROR: generated installer contains $CR_COUNT CR byte(s): $OUT_SH" >&2
  exit 1
fi
if command -v bash >/dev/null 2>&1; then
  bash -n "$OUT_TMP" || { echo "ERROR: bash -n failed on $OUT_SH" >&2; exit 1; }
fi
awk '/^__PAYLOAD_BELOW__$/{flag=1; next} flag' "$OUT_TMP" | base64 -d > "$TMPDIR/roundtrip.tar.gz"
RT_SHA=$(file_sha256 "$TMPDIR/roundtrip.tar.gz")
if [ "$RT_SHA" != "$TAR_SHA" ]; then
  echo "ERROR: round-trip payload SHA-256 mismatch (want $TAR_SHA, got $RT_SHA)" >&2
  exit 1
fi

mv -f "$OUT_TMP" "$OUT_SH"
OUT_SHA=$(file_sha256 "$OUT_SH")
printf '%s  %s\n' "$OUT_SHA" "$(basename "$OUT_SH")" > "${OUT_SH}.sha256"
echo "installer $VERSION linux/$ARCH $OUT_SHA"
