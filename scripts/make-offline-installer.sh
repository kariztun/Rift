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
set -uo pipefail
shopt -s extglob

# Rift __VERSION__ offline installer for linux/__ARCH__
# Installs: /usr/local/bin/rift, /usr/local/bin/rprobe, /usr/local/bin/rift-manager -> /usr/local/bin/rift,
#           /etc/systemd/system/riftd.service, /etc/systemd/system/rift@.service, /etc/rift/, /run/rift/
#
# Usage:
#   sudo bash rift-v__VERSION__-installer-__ARCH__.sh             # install/upgrade Rift __VERSION__ (single-daemon default)
#   sudo bash rift-v__VERSION__-installer-__ARCH__.sh --per-unit  # do not auto-enable riftd.service on fresh install
#   sudo bash rift-v__VERSION__-installer-__ARCH__.sh --rollback  # restore previous binary backup

VERSION="__VERSION__"
VER_TAG="v${VERSION#v}"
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

case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in *UTF-8*|*utf8*) ;; *) export LC_ALL=C.UTF-8 2>/dev/null || true ;; esac

# ======================================================================================
#  Terminal UI: graphite + electric violet accent, framed wordmark, checklist & cards
# ======================================================================================
IS_TTY=0; [ -t 1 ] && IS_TTY=1
USE_COLOR=0
if [ "${RIFT_FORCE_COLOR:-0}" = 1 ] || { [ "$IS_TTY" = 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-dumb}" != dumb ]; }; then USE_COLOR=1; fi
NCOL=8
TRUECOLOR=0
if [ "$USE_COLOR" = 1 ]; then
  NCOL=$(tput colors 2>/dev/null || echo 8)
  case "${TERM:-}" in *256color*) NCOL=256 ;; esac
  case "${COLORTERM:-}" in *truecolor*|*TRUECOLOR*|*24bit*|*24BIT*) TRUECOLOR=1; NCOL=256 ;; esac
  case "$NCOL" in ''|*[!0-9]*) NCOL=8 ;; esac
  RST=$'\e[0m'; BOLD=$'\e[1m'; RED=$'\e[31m'; GRN=$'\e[32m'; YEL=$'\e[33m'; GRY=$'\e[90m'
  if [ "$TRUECOLOR" = 1 ]; then
    VIO=$'\e[38;2;139;124;255m'
    VIO_HI=$'\e[38;2;169;157;255m'
    BLU=$'\e[38;2;96;165;250m'
    SKY=$'\e[38;2;56;189;248m'
    GRN=$'\e[38;2;52;211;153m'
    YEL=$'\e[38;2;251;191;36m'
    RED=$'\e[38;2;248;113;113m'
    GRY=$'\e[38;2;140;149;168m'
    DIM=$'\e[38;2;85;94;114m'
    CYN=$VIO_HI
    PILL_VIO=$'\e[48;2;139;124;255m\e[38;2;11;14;20m\e[1m'
    PILL_SKY=$'\e[48;2;31;43;63m\e[38;2;56;189;248m\e[1m'
    PILL_GRN=$'\e[48;2;23;45;40m\e[38;2;52;211;153m\e[1m'
  elif [ "$NCOL" -ge 256 ]; then
    VIO=$'\e[38;5;99m'; VIO_HI=$'\e[38;5;141m'; BLU=$'\e[38;5;75m'; SKY=$'\e[38;5;81m'
    GRN=$'\e[38;5;78m'; YEL=$'\e[38;5;221m'; RED=$'\e[38;5;210m'; GRY=$'\e[38;5;246m'; DIM=$'\e[38;5;240m'
    CYN=$VIO_HI
    PILL_VIO=$'\e[48;5;99m\e[38;5;16m\e[1m'
    PILL_SKY=$'\e[48;5;24m\e[38;5;81m\e[1m'
    PILL_GRN=$'\e[48;5;22m\e[38;5;78m\e[1m'
  else
    VIO=$'\e[35m'; VIO_HI=$'\e[35m'; BLU=$'\e[34m'; SKY=$'\e[36m'; DIM=$GRY; CYN=$'\e[36m'
    PILL_VIO=$BOLD; PILL_SKY=$'\e[36m'; PILL_GRN=$'\e[32m'
  fi
else
  RST=''; BOLD=''; RED=''; GRN=''; YEL=''; CYN=''; GRY=''; DIM=''; VIO=''; VIO_HI=''; BLU=''; SKY=''
  PILL_VIO=''; PILL_SKY=''; PILL_GRN=''
fi
ANIM=0
if [ "$IS_TTY" = 1 ] && [ "${RIFT_NO_ANIM:-0}" != 1 ]; then ANIM=1; fi

SPIN_PID=''
TMP=''
TMP_RIFT=''
TMP_RPROBE=''
TERM_COLS=80
BOXW=74
term_cols() {
  local c=${COLUMNS:-}
  if [ -z "$c" ] && [ "$IS_TTY" = 1 ]; then c=$(tput cols 2>/dev/null || echo 80); fi
  case "$c" in ''|*[!0-9]*) c=80 ;; esac
  [ "$c" -lt 30 ] && c=30
  TERM_COLS=$c
}
box_w() {
  term_cols
  local w=$((TERM_COLS - 4))
  [ "$w" -gt 74 ] && w=74
  [ "$w" -lt 42 ] && w=42
  BOXW=$w
}
cur_hide() { [ "$IS_TTY" = 1 ] && [ "$ANIM" = 1 ] && printf '\e[?25l'; return 0; }
cur_show() { [ "$IS_TTY" = 1 ] && printf '\e[?25h'; return 0; }
kill_spin() {
  if [ -n "$SPIN_PID" ]; then kill "$SPIN_PID" 2>/dev/null; wait "$SPIN_PID" 2>/dev/null; SPIN_PID=''; fi
  return 0
}
cleanup() {
  kill_spin
  cur_show
  [ -n "$TMP_RIFT" ] && rm -f "$TMP_RIFT"
  [ -n "$TMP_RPROBE" ] && rm -f "$TMP_RPROBE"
  [ -n "$TMP" ] && rm -rf "$TMP"
  return 0
}
trap cleanup EXIT
trap 'cleanup; printf "\n"; exit 130' INT
trap 'cleanup; exit 143' TERM HUP

rep() { local s; printf -v s '%*s' "$2" ''; printf '%s' "${s// /$1}"; }
VLEN=0
vlen() { local s=${1//$'\e'\[*([0-9;?])[a-zA-Z]/}; VLEN=${#s}; }
strip_ansi() { printf '%s' "${1//$'\e'\[*([0-9;?])[a-zA-Z]/}"; }
fit_plain() { # text max -> truncated plain text
  local s=$1 m=$2
  [ "$m" -le 0 ] && { printf ''; return 0; }
  if [ "${#s}" -le "$m" ]; then printf '%s' "$s"
  elif [ "$m" -eq 1 ]; then printf '%s' "${s:0:1}"
  else printf '%s…' "${s:0:$((m-1))}"; fi
}
ok()   { printf '  %s✔%s %s\n' "$GRN" "$RST" "$*"; }
warn() { printf '  %s!%s %s\n' "$YEL" "$RST" "$*"; }
err()  { printf '  %s✘%s %s\n' "$RED" "$RST" "$*"; }
hint() { printf '  %s%s%s\n' "$GRY" "$*" "$RST"; }
die()  { cur_show; err "$*"; exit 1; }
hr()   { box_w; printf '  %s%s%s\n' "$GRY" "$(rep ─ "$BOXW")" "$RST"; }
key_label() { printf '%s[%s]%s' "$CYN" "$1" "$RST"; }

# Signature mark: 22-col architectural RIFT wordmark inside a rounded obsidian Bento header
RIFT_WORD=(
  '┏━━┓  ━┳━  ┏━━╸  ━━┳━━'
  '┣━┳┛   ┃   ┣━╸     ┃  '
  '╹ ┗━  ━┻━  ╹       ╹  '
)
META_TELEGRAM='@kariztun'

now_ms() {
  local ms
  ms=$(date +%s%3N 2>/dev/null || true)
  case "$ms" in ''|*[!0-9]*) echo $((SECONDS * 1000)) ;; *) echo "$ms" ;; esac
}
fmt_dur() { # ms -> "0.1s"
  local ms=$1
  [ "$ms" -lt 100 ] && ms=100
  awk -v m="$ms" 'BEGIN{printf "%.1fs", m/1000}'
}
grad_word_row() {
  local s=$1
  if [ "$USE_COLOR" != 1 ]; then
    printf '%s' "$s"
    return 0
  fi
  printf '%s%s%s%s%s%s%s%s%s' \
    "$VIO" "${s:0:5}" \
    "$VIO_HI" "${s:5:5}" \
    "$BLU" "${s:10:6}" \
    "$SKY" "${s:16}" "$RST"
}
prog_bar() { # done total width
  local d=$1 t=$2 w=${3:-20} f i out=''
  [ "$t" -gt 0 ] || t=1
  [ "$d" -gt "$t" ] && d=$t
  f=$(( d * w / t ))
  if [ "$USE_COLOR" != 1 ]; then
    printf '%s%s' "$(rep '#' "$f")" "$(rep '-' $((w - f)))"
    return 0
  fi
  for ((i=0; i<w; i++)); do
    if [ "$i" -lt "$f" ]; then
      if [ "$i" -lt $((w / 3)) ]; then out+="${VIO}━"
      elif [ "$i" -lt $((w * 2 / 3)) ]; then out+="${BLU}━"
      else out+="${SKY}━"; fi
    else
      out+="${DIM}─"
    fi
  done
  printf '%s%s' "$out" "$RST"
}
header_pill() {
  local st=$1 tx=$2
  if [ "$USE_COLOR" = 1 ]; then
    printf '%s %s %s' "$st" "$tx" "$RST"
  else
    printf '[%s]' "$tx"
  fi
}

banner_frame() { # ver_label mode_label
  local vlab=${1:-$VER_TAG} mlab=${2:-SINGLE-DAEMON} i inner=72 pad
  local p_line
  p_line="$(header_pill "$PILL_VIO" "$vlab")  $(header_pill "$PILL_SKY" "OFFLINE")  $(header_pill "$PILL_GRN" "$mlab")"
  local l1="Spatial Tunnel Engine · linux/$EXPECTED_ARCH"
  local l2="github.com/kariztun/Rift · t.me/${META_TELEGRAM#@}"
  local side=("$p_line" "${GRY}${l1}${RST}" "${DIM}${l2}${RST}")
  local slens=()
  vlen "$p_line"; slens[0]=$VLEN
  slens[1]=${#l1}
  slens[2]=${#l2}
  printf '  %s╭%s╮%s\n' "$DIM" "$(rep ─ "$inner")" "$RST"
  for i in 0 1 2; do
    pad=$((inner - 2 - 22 - 5 - slens[i]))
    [ "$pad" -lt 1 ] && pad=1
    printf '  %s│%s  %s  %s│%s  %s%s%s│%s\n' \
      "$DIM" "$RST" "$(grad_word_row "${RIFT_WORD[$i]}")" "$DIM" "$RST" \
      "${side[$i]}" "$(rep ' ' "$pad")" "$DIM" "$RST"
  done
  printf '  %s╰%s╯%s\n' "$DIM" "$(rep ─ "$inner")" "$RST"
}

banner() {
  local vlab=${1:-$VER_TAG} mlab=${2:-SINGLE-DAEMON}
  term_cols
  if [ "$TERM_COLS" -lt 44 ]; then
    printf '  %s◈%s %sRIFT%s  %s  %slinux/%s%s\n' "$VIO_HI" "$RST" "$BOLD" "$RST" "$(header_pill "$PILL_VIO" "$vlab")" "$GRY" "$EXPECTED_ARCH" "$RST"
    return 0
  fi
  if [ "$TERM_COLS" -ge 78 ]; then
    banner_frame "$vlab" "$mlab"
  else
    local i
    for i in 0 1 2; do
      printf '  %s\n' "$(grad_word_row "${RIFT_WORD[$i]}")"
    done
    printf '  %s  %slinux/%s · github.com/kariztun/Rift%s\n' "$(header_pill "$PILL_VIO" "$vlab")" "$GRY" "$EXPECTED_ARCH" "$RST"
  fi
}

page() {
  echo
  banner "${1:-$VER_TAG}" "${2:-SINGLE-DAEMON}"
  echo
}

# ---- Obsidian Pipeline: vertical connected stepper with live progress & step timings ----
SPIN_FR=(⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏)
CL_LABELS=(); CL_N=0; CL_DONE=0; CL_TITLE='Installing Rift'; CL_T0=0; CL_STEP_T0=0
DETAIL=''; ERRMSG=''; WARNINGS=()
pipe_head_line() {
  local done=$1 tot=$2 pct=0
  [ "$tot" -gt 0 ] && pct=$((done * 100 / tot))
  [ "$pct" -gt 100 ] && pct=100
  local t_plain; t_plain=$(strip_ansi "$CL_TITLE")
  local pad=$((30 - ${#t_plain})); [ "$pad" -lt 2 ] && pad=2
  printf '  %s◆%s  %s%s%s %s%3d%%%s' "$VIO_HI" "$RST" "$CL_TITLE" "$(rep ' ' "$pad")" "$(prog_bar "$done" "$tot" 20)" "$GRN$BOLD" "$pct" "$RST"
}
cl_update_head() {
  [ "$ANIM" = 1 ] || return 0
  local up=$((CL_N * 2 + 2))
  printf '\e[%dA\r\e[K%s\e[%dB\r' "$up" "$(pipe_head_line "$CL_DONE" "$CL_N")" "$up"
}
cl_row() {
  local up=$((CL_N * 2 - $1 * 2))
  printf '\e[%dA\r\e[K%s\e[%dB\r' "$up" "$2" "$up"
}
cl_foot() {
  local line=$1
  if [ "$ANIM" = 1 ]; then
    printf '\e[1A\r\e[K%s\e[1B\r' "$line"
  else
    printf '%s\n' "$line"
  fi
}
cl_init() {
  local i num
  CL_LABELS=("$@"); CL_N=$#; CL_DONE=0; CL_T0=$(now_ms)
  printf '%s\n' "$(pipe_head_line 0 "$CL_N")"
  [ "$ANIM" = 1 ] || return 0
  for ((i=0; i<CL_N; i++)); do
    printf -v num '%02d' $((i + 1))
    printf '  %s│%s\n' "$DIM" "$RST"
    printf '  %s○%s  %s%s%s  %s%-12s%s\n' "$DIM" "$RST" "$DIM" "$num" "$RST" "$GRY" "${CL_LABELS[$i]}" "$RST"
  done
  printf '  %s╰──%s %sWorking…%s\n' "$DIM" "$RST" "$GRY" "$RST"
}
cl_start() {
  CL_STEP_T0=$(now_ms)
  [ "$ANIM" = 1 ] || return 0
  local idx=$1 label=${CL_LABELS[$1]} num
  printf -v num '%02d' $((idx + 1))
  cur_hide
  (
    local i=0 t0=$SECONDS up=$((CL_N * 2 - idx * 2)) el extra
    while :; do
      el=$((SECONDS - t0)); extra=''
      if [ "$el" -ge 1 ]; then extra="${DIM}${el}s${RST}"; fi
      printf '\e[%dA\r\e[K  %s%s%s  %s%s%s  %s%-12s%s  %s\e[%dB\r' \
        "$up" "$VIO_HI" "${SPIN_FR[$i]}" "$RST" "$DIM" "$num" "$RST" "$BOLD" "$label" "$RST" "$extra" "$up"
      i=$(( (i+1) % 10 )); sleep 0.1
    done
  ) &
  SPIN_PID=$!
}
cl_end() {
  local idx=$1 rc=$2 label=${CL_LABELS[$1]} line det='' num dur det_col="$GRY" icon dpad max_d=40
  kill_spin
  printf -v num '%02d' $((idx + 1))
  dur=$(fmt_dur $(( $(now_ms) - CL_STEP_T0 )))
  term_cols
  max_d=$((TERM_COLS - 32)); [ "$max_d" -gt 40 ] && max_d=40
  [ "$max_d" -lt 8 ] && max_d=8
  if [ -n "$DETAIL" ]; then
    det=$(fit_plain "$DETAIL" "$max_d")
  fi
  if [ "$idx" -eq 1 ] && [ "$rc" -eq 0 ]; then det_col="$GRN"; fi
  dpad=$((max_d - ${#det})); [ "$dpad" -lt 1 ] && dpad=1
  if [ "$rc" -eq 0 ]; then
    icon="${GRN}●${RST}"
    CL_DONE=$((CL_DONE + 1))
  elif [ "$rc" -eq 2 ]; then
    icon="${GRY}–${RST}"
    CL_DONE=$((CL_DONE + 1))
  else
    icon="${RED}✘${RST}"
    det_col="$RED"
  fi
  if [ "$TERM_COLS" -ge 72 ]; then
    line=$(printf '  %s  %s%s%s  %-12s  %s%s%s%s%s%s%s' "$icon" "$DIM" "$num" "$RST" "$label" "$det_col" "$det" "$RST" "$(rep ' ' "$dpad")" "$DIM" "$dur" "$RST")
  else
    line=$(printf '  %s  %s%s%s  %-12s  %s%s%s' "$icon" "$DIM" "$num" "$RST" "$label" "$det_col" "$det" "$RST")
  fi
  if [ "$ANIM" = 1 ]; then
    cl_row "$idx" "$line"
    cl_update_head
    cur_show
  else
    printf '%s\n' "$line"
  fi
}
run_step() {
  local idx=$1 rc; DETAIL=''; ERRMSG=''
  cl_start "$idx"
  "$2"; rc=$?
  cl_end "$idx" "$rc"
  if [ "$rc" -ne 0 ] && [ "$rc" -ne 2 ]; then echo; die "${ERRMSG:-step failed}"; fi
  return 0
}
pipeline_done() {
  local tot_s
  tot_s=$(fmt_dur $(( $(now_ms) - CL_T0 )))
  cl_foot "$(printf '  %s╰──%s %sReady in %s · %s%s' "$DIM" "$RST" "$GRN" "$tot_s" "$1" "$RST")"
}

box() {
  local w t=$1 l pad t_fit t_len d_len; shift
  box_w; w=$BOXW
  t_fit=$(fit_plain "$t" $((w - 6)))
  t_len=${#t_fit}
  d_len=$((w - t_len - 3)); [ "$d_len" -lt 1 ] && d_len=1
  printf '  %s╭─ %s%s%s %s╮%s\n' "$DIM" "$RST$VIO_HI$BOLD" "$t_fit" "$RST$DIM" "$(rep ─ "$d_len")" "$RST"
  for l in "$@"; do
    vlen "$l"
    if [ "$VLEN" -gt $((w - 2)) ]; then
      l=$(strip_ansi "$l")
      l=$(fit_plain "$l" $((w - 2)))
      VLEN=${#l}
    fi
    pad=$((w - 2 - VLEN)); [ "$pad" -lt 0 ] && pad=0
    printf '  %s│%s %s%*s %s│%s\n' "$DIM" "$RST" "$l" "$pad" '' "$DIM" "$RST"
  done
  printf '  %s╰%s╯%s\n' "$DIM" "$(rep ─ "$w")" "$RST"
}

summary_card() { # title bin_v eng_v cfg_v web_v rb_v cli_v
  local title=$1 bin_v=$2 eng_v=$3 cfg_v=$4 web_v=$5 rb_v=$6 cli_v=$7
  term_cols
  if [ "$TERM_COLS" -lt 78 ]; then
    box "$title" \
      "${DIM}Binary   ${RST} ${bin_v}" \
      "${DIM}Engine   ${RST} ${eng_v}" \
      "${DIM}Config   ${RST} ${cfg_v}" \
      "${DIM}Web UI   ${RST} ${web_v}" \
      "${DIM}Rollback ${RST} ${rb_v}" \
      "${DIM}CLI      ${RST} ${cli_v}"
    return 0
  fi
  local inner=72 lcol=34 rcol=34 t_fit t_len d_len
  t_fit=$(fit_plain "$title" $((inner - 6)))
  t_len=${#t_fit}
  d_len=$((inner - t_len - 3)); [ "$d_len" -lt 1 ] && d_len=1
  printf '  %s╭─ %s%s%s %s╮%s\n' "$DIM" "$RST$VIO_HI$BOLD" "$t_fit" "$RST$DIM" "$(rep ─ "$d_len")" "$RST"
  _srow() {
    local lk=$1 lv=$2 rk=$3 rv=$4 left right lp rp lv_max=$((lcol - 10)) rv_max=$((rcol - 10))
    vlen "$lv"
    if [ "$VLEN" -gt "$lv_max" ]; then lv=$(fit_plain "$(strip_ansi "$lv")" "$lv_max"); fi
    vlen "$rv"
    if [ "$VLEN" -gt "$rv_max" ]; then rv=$(fit_plain "$(strip_ansi "$rv")" "$rv_max"); fi
    left="${DIM}$(printf '%-9s' "$lk")${RST} ${lv}"
    right="${DIM}$(printf '%-9s' "$rk")${RST} ${rv}"
    vlen "$left"; lp=$((lcol - VLEN)); [ "$lp" -lt 0 ] && lp=0
    vlen "$right"; rp=$((rcol - VLEN)); [ "$rp" -lt 0 ] && rp=0
    printf '  %s│%s %s%*s%s│%s  %s%*s%s│%s\n' \
      "$DIM" "$RST" "$left" "$lp" '' "$DIM" "$RST" "$right" "$rp" '' "$DIM" "$RST"
  }
  _srow "Binary" "$bin_v" "Web UI" "$web_v"
  _srow "Engine" "$eng_v" "Rollback" "$rb_v"
  _srow "Config" "$cfg_v" "CLI" "$cli_v"
  printf '  %s╰%s╯%s\n' "$DIM" "$(rep ─ "$inner")" "$RST"
}

is_stale() {
  local pid; pid=$(systemctl show -p MainPID --value "rift@$1" 2>/dev/null)
  [ -n "$pid" ] && [ "$pid" != 0 ] && [[ "$(readlink "/proc/$pid/exe" 2>/dev/null)" == *"(deleted)"* ]]
}
panel_port_of() {
  [ -f "$CONF/panel.conf" ] || return 0
  sed -n 's/.*"port"[[:space:]]*:[[:space:]]*\([0-9]*\).*/\1/p; s/^[[:space:]]*port[[:space:]]*[:=][[:space:]]*\([0-9]*\).*/\1/p; s/^[[:space:]]*listen[[:space:]]*[:=][[:space:]]*[^:]*:\([0-9]*\).*/\1/p' "$CONF/panel.conf" 2>/dev/null | head -1
}

usage() {
  cat <<USAGEEOF
Rift offline installer ($VER_TAG · linux/$EXPECTED_ARCH)
Usage: sudo bash $(basename "$0") [options]

Options:
  --per-unit         Keep per-unit services (rift@.service) instead of single-daemon on fresh installs
  --rollback         Restore previous binary backup (rift.prev / rift.bak)
  -h, --help         Show this help screen

Environment:
  RIFT_PANEL=0       Skip auto-enabling the web panel on fresh install
  RIFT_PANEL_DOMAIN  Set up the web panel with HTTPS on this domain
  RIFT_YES=1         Skip interactive prompts (non-interactive install)
  RIFT_NO_ANIM=1     Disable animations and spinners
  RIFT_FORCE_COLOR=1 Force ANSI color output even when not a TTY
  NO_COLOR=1         Disable colored ANSI formatting
USAGEEOF
}

ACTION="install"
PER_UNIT=0
for arg in "$@"; do
  case "$arg" in
    --rollback) ACTION="rollback" ;;
    --per-unit) PER_UNIT=1 ;;
    -h|--help) usage; exit 0 ;;
    *) die "Unknown option: $arg (use --per-unit, --rollback, or --help)" ;;
  esac
done

save_side() { # kharej|iran : the manager reads it so it never asks again
  mkdir -p "$CONF"; touch "$CONF/.manager.conf"; chmod 600 "$CONF/.manager.conf"
  sed -i '/^side=/d' "$CONF/.manager.conf"; echo "side=$1" >>"$CONF/.manager.conf"
}
tunnel_list() { local f b; for f in "$CONF"/*.yml; do [ -e "$f" ] || continue; b=${f##*/}; echo "${b%.yml}"; done; }
is_hidden() { # pairing link, auto helpers and reverse companions: never counted or listed as tunnels
  [ -e "$CONF/$1.link" ] || [ -e "$CONF/$1.autoext" ] || { [ "${1%-r}" != "$1" ] && [ -e "$CONF/${1%-r}.yml" ]; }
}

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

# ---- rollback flow ----
RB_SRC=""
RB_RSRC=""
RB_VER=""

step_rb_locate() {
  if [ "$(uname -s)" != "Linux" ]; then ERRMSG="This installer is for Linux servers."; return 1; fi
  if [ "$(id -u)" -ne 0 ]; then ERRMSG="Please run as root (sudo bash $0 --rollback)."; return 1; fi
  if [ -f "$PREV" ]; then
    RB_SRC="$PREV"
  elif [ -f "$BACKUP" ]; then
    RB_SRC="$BACKUP"
  else
    ERRMSG="No backup found at $PREV or $BACKUP."
    return 1
  fi
  if [ -f "$RPROBE_PREV" ]; then
    RB_RSRC="$RPROBE_PREV"
  elif [ -f "$RPROBE_BACKUP" ]; then
    RB_RSRC="$RPROBE_BACKUP"
  fi
  RB_VER="$("$RB_SRC" -version 2>/dev/null | awk '{print $2; exit}' || echo unknown)"
  [ -n "$RB_VER" ] || RB_VER="unknown"
  DETAIL="v${RB_VER#v} · $(basename "$RB_SRC")"
  return 0
}

step_rb_restore() {
  mkdir -p /usr/local/bin
  TMP_RIFT="$(mktemp /usr/local/bin/.rift-rb.XXXXXX)" || { ERRMSG="Could not create temp file in /usr/local/bin."; return 1; }
  cp -pf "$RB_SRC" "$TMP_RIFT" || { ERRMSG="Failed to copy backup $RB_SRC."; return 1; }
  chmod 0755 "$TMP_RIFT" || { ERRMSG="Failed to chmod restored rift."; return 1; }
  mv -f "$TMP_RIFT" "$TARGET" || { ERRMSG="Failed to replace $TARGET."; return 1; }
  TMP_RIFT=''
  ln -sf "$TARGET" "$MGR"
  if [ -n "$RB_RSRC" ]; then
    TMP_RPROBE="$(mktemp /usr/local/bin/.rprobe-rb.XXXXXX)" || { ERRMSG="Could not create temp file for rprobe."; return 1; }
    cp -pf "$RB_RSRC" "$TMP_RPROBE" || { ERRMSG="Failed to copy backup $RB_RSRC."; return 1; }
    chmod 0755 "$TMP_RPROBE" || { ERRMSG="Failed to chmod restored rprobe."; return 1; }
    mv -f "$TMP_RPROBE" "$RPROBE_TARGET" || { ERRMSG="Failed to replace $RPROBE_TARGET."; return 1; }
    TMP_RPROBE=''
    DETAIL="$TARGET + rprobe"
  else
    DETAIL="$TARGET"
  fi
  return 0
}

step_rb_restart() {
  if ! command -v systemctl >/dev/null 2>&1; then
    DETAIL="no systemd (files restored)"
    return 2
  fi
  if systemctl is-active --quiet rift-panel.service 2>/dev/null; then
    systemctl restart rift-panel.service >/dev/null 2>&1 || WARNINGS+=("Could not restart rift-panel.service")
  fi
  if systemctl is-active --quiet riftd.service 2>/dev/null; then
    if ! systemctl restart riftd.service >"$TMP/sys.err" 2>&1; then
      ERRMSG="riftd.service failed to restart: $(head -n 3 "$TMP/sys.err" 2>/dev/null | tr '\n' ' ')"
      return 1
    fi
    if ! systemctl is-active --quiet riftd.service || ! wait_for_daemon_sock; then
      ERRMSG="riftd.service did not become ready after restart."
      return 1
    fi
    DETAIL="riftd.service restarted"
  elif systemctl list-units --type=service --state=running 'rift@*.service' --no-legend 2>/dev/null | grep -q 'rift@'; then
    WARNINGS+=("Per-unit tunnels (rift@*) are running; restart them to load v${RB_VER#v}.")
    DETAIL="per-unit active (restart when ready)"
  else
    DETAIL="no active rift service"
    return 2
  fi
  return 0
}

if [ "$ACTION" = "rollback" ]; then
  TMP="$(mktemp -d)"
  page "Rollback" "linux/$EXPECTED_ARCH"
  cl_init "Locate Backup" "Restore Files" "Restart Services"
  run_step 0 step_rb_locate
  run_step 1 step_rb_restore
  run_step 2 step_rb_restart
  echo
  for _w in ${WARNINGS[@]+"${WARNINGS[@]}"}; do warn "$_w"; done
  [ "${#WARNINGS[@]}" -gt 0 ] && echo
  box "Rolled back to v${RB_VER#v}" \
    "${GRY}command   ${RST} ${CYN}rift${RST}" \
    "${GRY}binary    ${RST} $TARGET" \
    "${GRY}restored  ${RST} $RB_SRC" \
    "${GRY}config    ${RST} $CONF preserved"
  echo
  ok "Done."
  exit 0
fi

# ---- install / upgrade flow ----
OLD=""
RIFT_SRC=""
RPROBE_SRC=""
SCRIPT_PATH="$0"

step_arch() {
  local raw_arch cmd
  if [ "$(uname -s)" != "Linux" ]; then ERRMSG="This installer is for Linux servers."; return 1; fi
  if [ "$(id -u)" -ne 0 ]; then ERRMSG="Please run as root (sudo bash $SCRIPT_PATH)."; return 1; fi
  for cmd in awk base64 tar sha256sum mktemp; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      ERRMSG="Missing required tool: $cmd"
      return 1
    fi
  done
  raw_arch="$(uname -m)"
  case "$EXPECTED_ARCH:$raw_arch" in
    amd64:x86_64|amd64:amd64|arm64:aarch64|arm64:arm64) ;;
    *) ERRMSG="This installer is for linux/$EXPECTED_ARCH (detected: $raw_arch)."; return 1 ;;
  esac
  if [ -x "$TARGET" ]; then
    OLD="$("$TARGET" -version 2>/dev/null | awk '{print $2; exit}' || true)"
  fi
  if [ -n "$OLD" ]; then
    DETAIL="linux/$EXPECTED_ARCH · $VER_TAG (from v${OLD#v})"
  else
    DETAIL="linux/$EXPECTED_ARCH · $VER_TAG"
  fi
  return 0
}

step_payload() {
  local actual_tar actual_rift actual_rprobe
  if ! awk '/^__PAYLOAD_BELOW__$/{flag=1; next} flag' "$SCRIPT_PATH" | base64 -d >"$TMP/payload.tar.gz" 2>"$TMP/dec.err"; then
    ERRMSG="Failed to decode embedded payload."
    return 1
  fi
  actual_tar="$(sha256sum "$TMP/payload.tar.gz" | awk '{print $1}')"
  if [ "$actual_tar" != "$EXPECTED_TAR_SHA256" ]; then
    ERRMSG="Payload archive SHA-256 mismatch (expected $EXPECTED_TAR_SHA256, got $actual_tar)."
    return 1
  fi
  if ! tar -xzf "$TMP/payload.tar.gz" -C "$TMP" 2>"$TMP/tar.err"; then
    ERRMSG="Failed to extract embedded payload archive."
    return 1
  fi
  RIFT_SRC="$TMP/rift-linux-$EXPECTED_ARCH"
  RPROBE_SRC="$TMP/rift-rprobe-linux-$EXPECTED_ARCH"
  actual_rift="$(sha256sum "$RIFT_SRC" | awk '{print $1}')"
  if [ "$actual_rift" != "$EXPECTED_RIFT_SHA256" ]; then
    ERRMSG="rift SHA-256 mismatch (expected $EXPECTED_RIFT_SHA256, got $actual_rift)."
    return 1
  fi
  actual_rprobe="$(sha256sum "$RPROBE_SRC" | awk '{print $1}')"
  if [ "$actual_rprobe" != "$EXPECTED_RPROBE_SHA256" ]; then
    ERRMSG="rprobe SHA-256 mismatch (expected $EXPECTED_RPROBE_SHA256, got $actual_rprobe)."
    return 1
  fi
  chmod 0755 "$RIFT_SRC" "$RPROBE_SRC"
  DETAIL="SHA-256 verified · rift + rprobe"
  return 0
}

step_install() {
  mkdir -p /usr/local/bin || { ERRMSG="Could not create /usr/local/bin."; return 1; }
  if [ -f "$TARGET" ]; then
    cp -pf "$TARGET" "$BACKUP" || WARNINGS+=("Could not save backup copy at $BACKUP.")
    if [ -n "$OLD" ] && [ "${OLD#v}" != "${VERSION#v}" ]; then
      cp -pf "$TARGET" "$PREV" || WARNINGS+=("Could not save previous binary at $PREV.")
    fi
  fi
  if [ -f "$RPROBE_TARGET" ]; then
    cp -pf "$RPROBE_TARGET" "$RPROBE_BACKUP" 2>/dev/null || true
    cp -pf "$RPROBE_TARGET" "$RPROBE_PREV" 2>/dev/null || true
  fi
  TMP_RIFT="$(mktemp /usr/local/bin/.rift-new.XXXXXX)" || { ERRMSG="Could not create staging file in /usr/local/bin."; return 1; }
  TMP_RPROBE="$(mktemp /usr/local/bin/.rprobe-new.XXXXXX)" || { ERRMSG="Could not create staging file for rprobe."; return 1; }
  cp -pf "$RIFT_SRC" "$TMP_RIFT" || { ERRMSG="Failed to stage rift binary."; return 1; }
  cp -pf "$RPROBE_SRC" "$TMP_RPROBE" || { ERRMSG="Failed to stage rprobe binary."; return 1; }
  chmod 0755 "$TMP_RIFT" "$TMP_RPROBE" || { ERRMSG="Failed to set executable permissions."; return 1; }
  mv -f "$TMP_RIFT" "$TARGET" || { ERRMSG="Failed to install $TARGET."; return 1; }
  TMP_RIFT=''
  mv -f "$TMP_RPROBE" "$RPROBE_TARGET" || { ERRMSG="Failed to install $RPROBE_TARGET."; return 1; }
  TMP_RPROBE=''
  ln -sf "$TARGET" "$MGR"
  if command -v setcap >/dev/null 2>&1; then
    setcap -r "$TARGET" 2>/dev/null || true
    setcap -r "$RPROBE_TARGET" 2>/dev/null || true
  fi
  DETAIL="$TARGET + rprobe"
  return 0
}

step_systemd() {
  write_units
  if ! command -v systemctl >/dev/null 2>&1; then
    DETAIL="units written (no systemd)"
    return 2
  fi
  if ! systemctl daemon-reload >"$TMP/sys.err" 2>&1; then
    ERRMSG="systemctl daemon-reload failed: $(head -n 3 "$TMP/sys.err" 2>/dev/null | tr '\n' ' ')"
    return 1
  fi
  if systemctl is-active --quiet rift-panel.service 2>/dev/null; then
    systemctl restart rift-panel.service >/dev/null 2>&1 || WARNINGS+=("Could not restart rift-panel.service")
  fi
  if systemctl is-active --quiet riftd.service 2>/dev/null; then
    if ! systemctl restart riftd.service >"$TMP/sys.err" 2>&1; then
      ERRMSG="riftd.service failed to restart: $(head -n 3 "$TMP/sys.err" 2>/dev/null | tr '\n' ' ')"
      return 1
    fi
    if ! systemctl is-active --quiet riftd.service || ! wait_for_daemon_sock; then
      ERRMSG="riftd.service failed to become ready after restart."
      return 1
    fi
    DETAIL="riftd.service restarted"
  elif systemctl list-units --type=service --state=running 'rift@*.service' --no-legend 2>/dev/null | grep -q 'rift@'; then
    local reloaded=0 u
    while IFS= read -r u; do
      [ -n "$u" ] || continue
      if is_stale "$u"; then
        systemctl restart "rift@$u" >/dev/null 2>&1 && reloaded=$((reloaded + 1)) || true
      fi
    done < <(tunnel_list)
    if [ "$reloaded" -gt 0 ]; then
      DETAIL="$reloaded tunnel(s) reloaded ($VER_TAG)"
    else
      DETAIL="units active (per-unit)"
    fi
  elif [ "$PER_UNIT" = "0" ]; then
    if ! systemctl enable --now riftd.service >"$TMP/sys.err" 2>&1; then
      ERRMSG="Failed to enable/start riftd.service: $(head -n 3 "$TMP/sys.err" 2>/dev/null | tr '\n' ' ')"
      return 1
    fi
    if ! systemctl is-active --quiet riftd.service || ! wait_for_daemon_sock; then
      ERRMSG="riftd.service did not create $SOCK in time."
      return 1
    fi
    if [ ! -f "$CONF/.daemon-enabled" ] && ls "$CONF"/*.yml >/dev/null 2>&1; then
      "$TARGET" start-all >/dev/null 2>&1 || WARNINGS+=("Some existing tunnel config(s) failed to start; run 'rift start-all'.")
    fi
    DETAIL="riftd.service enabled & active"
  else
    DETAIL="rift@.service ready (per-unit)"
  fi
  return 0
}

step_boost() {
  local cc qdisc
  if [ -f "$CONF/.boost-off" ]; then
    DETAIL="opted out (boost --undo)"
    return 2
  fi
  if is_container_host; then
    DETAIL="skipped (container)"
    return 2
  fi
  "$TARGET" boost auto >/dev/null 2>&1 || true
  cc=$(cat /proc/sys/net/ipv4/tcp_congestion_control 2>/dev/null || echo "")
  qdisc=$(cat /proc/sys/net/core/default_qdisc 2>/dev/null || echo "")
  DETAIL="${cc:-bbr} · ${qdisc:-fq} · 64 MB buffers"
  return 0
}

TMP="$(mktemp -d)"
init_mode_pill="SINGLE-DAEMON"
[ "$PER_UNIT" = "1" ] && init_mode_pill="PER-UNIT"
if [ -x "$TARGET" ]; then
  CL_TITLE="${BOLD}Deploying Rift${RST}"
else
  CL_TITLE="${BOLD}Installing Rift${RST}"
fi
page "$VER_TAG" "$init_mode_pill"
cl_init \
  "Environment" \
  "Payload" \
  "Binaries" \
  "Daemon" \
  "Kernel"

run_step 0 step_arch
run_step 1 step_payload
run_step 2 step_install
run_step 3 step_systemd
run_step 4 step_boost
pipeline_done "all services on $VER_TAG"
echo

for _w in ${WARNINGS[@]+"${WARNINGS[@]}"}; do warn "$_w"; done
[ "${#WARNINGS[@]}" -gt 0 ] && echo

# ---- web panel (auto-enabled on fresh install over HTTP on a random port; set RIFT_PANEL=0 to opt out) ----
if [ "${RIFT_FROM_MANAGER:-0}" != 1 ] && [ "${RIFT_PANEL:-1}" != 0 ] && [ ! -f "$CONF/panel.conf" ] && command -v systemctl >/dev/null 2>&1; then
  panel_args=(on --http --setup)
  [ -n "${RIFT_PANEL_DOMAIN:-}" ] && panel_args=(on --domain "$RIFT_PANEL_DOMAIN" --setup)
  if [ -t 0 ] && [ -t 1 ] && [ "${RIFT_YES:-0}" != 1 ]; then
    RIFT_INSTALL_HANDOFF=1 "$TARGET" panel "${panel_args[@]}" || warn "Web panel could not start (rift panel on)."
  elif [ -t 1 ] && [ -r /dev/tty ] && [ "${RIFT_YES:-0}" != 1 ]; then
    RIFT_INSTALL_HANDOFF=1 "$TARGET" panel "${panel_args[@]}" </dev/tty || warn "Web panel could not start (rift panel on)."
  else
    NONINTERACTIVE=1 "$TARGET" panel "${panel_args[@]}" || warn "Web panel could not start (rift panel on)."
  fi
  echo
fi

# ---- summary card ----
total=0; running=0; daemon_running=0; daemon_up_names=' '
if command -v systemctl >/dev/null 2>&1 && systemctl is-active -q riftd.service 2>/dev/null; then
  daemon_running=1
  while IFS= read -r _dn; do
    [ -n "$_dn" ] && daemon_up_names="$daemon_up_names$_dn "
  done < <("$TARGET" daemon status 2>/dev/null | awk '$2 == "active" { print $1 }')
  if [ "$daemon_up_names" = " " ] && [ -f "$CONF/.daemon-enabled" ]; then
    while IFS= read -r _dn; do
      [ -n "$_dn" ] && daemon_up_names="$daemon_up_names$_dn "
    done <"$CONF/.daemon-enabled"
  fi
fi
while IFS= read -r n; do
  [ -n "$n" ] || continue
  is_hidden "$n" && continue
  total=$((total+1))
  if [ "$daemon_running" = 1 ]; then
    case "$daemon_up_names" in *" $n "*) running=$((running+1)) ;; esac
  elif command -v systemctl >/dev/null 2>&1 && systemctl is-active -q "rift@$n" 2>/dev/null; then
    running=$((running+1))
  fi
done < <(tunnel_list)

prev=''; [ -x "$PREV" ] && prev=$("$PREV" -version 2>/dev/null | awk '{print $2; exit}')
if [ -n "$OLD" ] && [ "${OLD#v}" = "${VERSION#v}" ]; then
  title="REINSTALLED · $VER_TAG"
elif [ -n "$OLD" ]; then
  title="UPGRADED · v${OLD#v} → $VER_TAG"
else
  title="INSTALLED · $VER_TAG"
fi

mode_label="per-unit"
[ "$daemon_running" = 1 ] && mode_label="riftd (single)"
bin_label="rift"
[ -x "$RPROBE_TARGET" ] && bin_label="rift + rprobe"
pport=$(panel_port_of)
if command -v systemctl >/dev/null 2>&1 && systemctl is-active -q rift-panel.service 2>/dev/null && [ -n "$pport" ]; then
  web_label="${SKY}:${pport}${RST} ${GRN}active${RST}"
elif command -v systemctl >/dev/null 2>&1 && systemctl is-active -q rift-panel.service 2>/dev/null; then
  web_label="${GRN}active${RST}"
else
  web_label="${GRY}off${RST}"
fi
rb_label="${GRY}none${RST}"
[ -n "$prev" ] && rb_label="${GRY}${prev} saved${RST}"
summary_card "$title" \
  "$bin_label" \
  "$mode_label" \
  "${GRY}${CONF} · ${total} tunnel$([ "$total" = 1 ] || echo s)${RST}" \
  "$web_label" \
  "$rb_label" \
  "${VIO_HI}${BOLD}rift${RST}"
echo

if [ "${RIFT_FROM_MANAGER:-0}" = 1 ]; then exit 0; fi

if [ "$IS_TTY" = 1 ] && [ "${RIFT_YES:-0}" != 1 ] && [ "${NONINTERACTIVE:-0}" != 1 ] && [ -r /dev/tty ]; then
  printf '  %s▸%s  %sPress Enter to open Rift CLI%s  %s(any other key to exit)%s ' "$VIO_HI" "$RST" "$BOLD" "$RST" "$GRY" "$RST"
  _k=''
  IFS= read -rsn1 _k </dev/tty || _k='q'
  printf '\n'
  if [ -z "$_k" ]; then
    exec "$TARGET" </dev/tty
  fi
else
  printf '  %s●%s  Ready. Run %srift%s anytime to open the CLI.\n' "$GRN" "$RST" "$BOLD$VIO_HI" "$RST"
fi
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
