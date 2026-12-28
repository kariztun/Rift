#!/bin/sh
# Reproducible Rift build: static linux/amd64 and linux/arm64 binaries in dist/ with a .sha256 next to each.
# `windows` builds rift-windows-amd64.exe (no ICMP) on request only: releases are Linux-only since 4.5.1.
# Also builds the rprobe path prober as rift-rprobe-linux-{amd64,arm64} (and -windows-amd64.exe with `windows`).
# Builds self-extracting offline installers as rift-v<ver>-installer-{amd64,arm64}.sh (set RIFT_NO_OFFLINE=1 to skip).
# install.sh ships in dist/ too, so the signed SHA256SUMS covers the installer that runs as root.
# Usage: build.sh [amd64|arm64|windows ...]   (default: amd64 arm64)
# Go: `go` on PATH (or $GO).
# Prints one line per binary and "BUILD_OK <version>" at the end, or "BUILD_FAIL <step>".
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
cd "$HERE"
GO=${GO:-$(command -v go || true)}
[ -n "$GO" ] || { echo "BUILD_FAIL no-go (install Go 1.26+)"; exit 1; }
VER=$(sed -n 's/^const Version = "\([0-9A-Za-z.+-]*\)".*/\1/p' rift/version.go)
[ -n "$VER" ] || { echo "BUILD_FAIL version (rift/version.go)"; exit 1; }
ARCHES=${*:-"amd64 arm64"}
export CGO_ENABLED=0
mkdir -p dist
rm -f dist/rift-* dist/install.sh dist/SHA256SUMS dist/SHA256SUMS.sig
for a in $ARCHES; do
  case "$a" in
    amd64|arm64) os=linux; arch=$a; out="dist/rift-linux-$a" ;;
    windows) os=windows; arch=amd64; out="dist/rift-windows-amd64.exe" ;;
    *) echo "BUILD_FAIL arch $a"; exit 1 ;;
  esac
  GOOS=$os GOARCH=$arch "$GO" build -trimpath -ldflags "-s -w -buildid=" -o "$out" ./cmd/rift || { echo "BUILD_FAIL build $a"; exit 1; }
  # sha256sum on Linux, shasum on macOS. The file is one standard "<hex>  <name>" line (since 2.0.1), so
  # `sha256sum -c` works next to the binary; readers that take the first field (install.sh, the bot) are unaffected.
  if command -v sha256sum >/dev/null 2>&1; then sum=$(sha256sum "$out" | cut -d' ' -f1); else sum=$(shasum -a 256 "$out" | cut -d' ' -f1); fi
  printf '%s  %s\n' "$sum" "${out##*/}" > "$out.sha256"
  echo "rift $VER $os/$arch $sum"
done
# The ICMP path prober (cmd/rprobe) ships too, matching ARCHES; the SHA256SUMS glob below picks it up.
for a in $ARCHES; do
  case "$a" in
    amd64|arm64) os=linux; arch=$a; out="dist/rift-rprobe-linux-$a" ;;
    windows) os=windows; arch=amd64; out="dist/rift-rprobe-windows-amd64.exe" ;;
  esac
  GOOS=$os GOARCH=$arch "$GO" build -trimpath -ldflags "-s -w -buildid=" -o "$out" ./cmd/rprobe || { echo "BUILD_FAIL build rprobe $a"; exit 1; }
  if command -v sha256sum >/dev/null 2>&1; then sum=$(sha256sum "$out" | cut -d' ' -f1); else sum=$(shasum -a 256 "$out" | cut -d' ' -f1); fi
  printf '%s  %s\n' "$sum" "${out##*/}" > "$out.sha256"
  echo "rprobe $VER $os/$arch $sum"
done
# Build self-extracting offline installers for Linux targets (rift + rprobe + systemd single-daemon setup).
if [ "${RIFT_NO_OFFLINE:-0}" != "1" ]; then
  for a in $ARCHES; do
    case "$a" in
      amd64|arm64)
        sh "$HERE/scripts/make-offline-installer.sh" "$VER" "$a" "dist/rift-linux-$a" "dist/rift-rprobe-linux-$a" "dist/rift-v$VER-installer-$a.sh" || { echo "BUILD_FAIL offline-installer $a"; exit 1; }
        ;;
    esac
  done
fi
# The installer is a release asset too: rift update fetches install.sh from the release and verifies it
# against the signed SHA256SUMS, so keep it in dist/ before the checksums are made.
cp install.sh dist/install.sh
# The release's signed checksum list: install.sh verifies the RSA signature against the public key baked into it,
# so a download that went through RIFT_PROXY (or any tampered copy) cannot pair a swapped binary with its own
# checksum. RIFT_SIGN_KEY: the private PEM itself (the release workflow passes the secret's contents) or a path to it.
# Normalize Windows Git Bash's binary marker (' *') to standard GNU two-space ('  ') format.
if command -v sha256sum >/dev/null 2>&1; then
  (cd dist && sha256sum rift-* install.sh | grep -v '\.sha256$' | sed 's/^\([0-9a-f]\{64\}\) \*/\1  /' > SHA256SUMS)
elif command -v shasum >/dev/null 2>&1; then
  (cd dist && shasum -a 256 rift-* install.sh | grep -v '\.sha256$' | sed 's/^\([0-9a-f]\{64\}\) \*/\1  /' > SHA256SUMS)
fi
if [ -f dist/SHA256SUMS ] && [ -n "${RIFT_SIGN_KEY:-}" ]; then
  key=$RIFT_SIGN_KEY
  if [ ! -f "$key" ]; then # the PEM text: hand it to openssl through a private temp file
    key=$(mktemp)
    trap 'rm -f "$key"' EXIT
    chmod 600 "$key"
    printf '%s\n' "$RIFT_SIGN_KEY" > "$key"
  fi
  openssl dgst -sha256 -sign "$key" -out dist/SHA256SUMS.sig dist/SHA256SUMS || { echo "BUILD_FAIL sign"; exit 1; }
  echo "SHA256SUMS signed"
fi
echo "BUILD_OK $VER"
