#!/usr/bin/env bash
# Rift installer.
#   bash <(curl -fsSL https://raw.githubusercontent.com/kariztun/rift/main/install.sh)
# Options:
#   --version vX.Y.Z   install that release instead of the latest
#   --force            reinstall even when the same version is already installed
#   --daemon           switch existing per-unit tunnels to single-daemon mode (riftd.service)
#   --per-unit         keep per-unit services (rift@.service) instead of single-daemon on fresh installs
#   --uninstall        stop every tunnel and remove Rift (asks before deleting /etc/rift)
# Environment:
#   RIFT_PROXY=https://ghproxy.net/   prefix for every GitHub URL (when github.com is blocked). Trust-on-first-use:
#                                    a mirror could change the installer script itself. The release binary is
#                                    RSA-verified against the signed SHA256SUMS.
#   RIFT_CURL_PROXY=socks5h://...     HTTP/SOCKS5 proxy passed to curl -x for GitHub downloads and tag resolution
#   RIFT_OFFLINE_DIR=/path/to/dir     directory containing an unpacked offline release bundle (binary + SHA256SUMS*)
#   RIFT_REPO=owner/name              fork to install from
#   RIFT_SIG_PUB=/path/to/pub.pem     another release-signing public key (forks)
#   RIFT_SKIP_CHECKSUM=1              install a local dist/ binary that has no .sha256 file
#   RIFT_NO_ANIM=1                    no animations (also automatic when output is not a terminal)
#   NO_COLOR=1                       no colours
# Installs: /usr/local/bin/rift, /usr/local/bin/rprobe, /usr/local/bin/rift-manager -> /usr/local/bin/rift (compat symlink),
#           /etc/systemd/system/riftd.service, /etc/systemd/system/rift@.service, /etc/rift/
set -uo pipefail
shopt -s extglob

REPO=${RIFT_REPO:-kariztun/rift}
PROXY=${RIFT_PROXY:-}
BIN=${RIFT_BIN:-/usr/local/bin/rift}
case "$BIN" in
  */*) RPROBE_BIN=${RIFT_RPROBE_BIN:-${BIN%/*}/rprobe} ;;
  *) RPROBE_BIN=${RIFT_RPROBE_BIN:-rprobe} ;;
esac
MGR=${RIFT_MGR:-/usr/local/bin/rift-manager}
UNIT=${RIFT_UNIT:-/etc/systemd/system/rift@.service}
DAEMON_UNIT=${RIFT_DAEMON_UNIT:-/etc/systemd/system/riftd.service}
CONF=${RIFT_CONF:-/etc/rift}
RUN=${RIFT_RUN:-/run/rift}
HAS_RPROBE=0
RPROBE_NAME=''
VERSION=latest
FORCE=0
DAEMON_MODE=0
PER_UNIT_MODE=0
MODE=install
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" 2>/dev/null && pwd || echo /nonexistent)
# Local files (dist/ build, offline bundle) are used only when this script sits in a real checkout or
# unpacked release, or when rift update --from points RIFT_OFFLINE_DIR at a verified local directory.
if [ -n "${RIFT_OFFLINE_DIR:-}" ]; then
  [ "$RIFT_OFFLINE_DIR" = "/" ] || RIFT_OFFLINE_DIR=${RIFT_OFFLINE_DIR%/}
fi
if [ -n "${RIFT_OFFLINE_DIR:-}" ] && [ -d "$RIFT_OFFLINE_DIR" ]; then HERE=$RIFT_OFFLINE_DIR
elif [ "${RIFT_FROM_MANAGER:-0}" = 1 ] || [ ! -f "$HERE/install.sh" ]; then HERE=/nonexistent; fi

case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in *UTF-8*|*utf8*) ;; *) export LC_ALL=C.UTF-8 2>/dev/null || true ;; esac

# ======================================================================================
#  Terminal UI: graphite + cyan accent, kite mark, reveal, checklist & rounded cards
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
cleanup() { kill_spin; cur_show; [ -n "$TMP" ] && rm -rf "$TMP"; return 0; }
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
grad_word_row() { # row_text : Electric Violet -> Blue -> Sky Cyan across the 4 letters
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
prog_bar() { # done total width -> gradient progress bar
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
header_pill() { # style text
  local st=$1 tx=$2
  if [ "$USE_COLOR" = 1 ]; then
    printf '%s %s %s' "$st" "$tx" "$RST"
  else
    printf '[%s]' "$tx"
  fi
}

banner_frame() { # ver_label mode_label
  local vlab=${1:-INSTALLER} mlab=${2:-SINGLE-DAEMON} i inner=72 pad
  local p_line
  p_line="$(header_pill "$PILL_VIO" "$vlab")  $(header_pill "$PILL_SKY" "RSA-3072")  $(header_pill "$PILL_GRN" "$mlab")"
  local l1="Spatial Tunnel Engine · linux/$ARCH"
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

banner() { # [ver_label] [mode_label]
  local vlab=${1:-INSTALLER} mlab=${2:-SINGLE-DAEMON}
  term_cols
  if [ "$TERM_COLS" -lt 44 ]; then
    printf '  %s◈%s %sRIFT%s  %s  %slinux/%s%s\n' "$VIO_HI" "$RST" "$BOLD" "$RST" "$(header_pill "$PILL_VIO" "$vlab")" "$GRY" "$ARCH" "$RST"
    return 0
  fi
  if [ "$TERM_COLS" -ge 78 ]; then
    banner_frame "$vlab" "$mlab"
  else
    local i
    for i in 0 1 2; do
      printf '  %s\n' "$(grad_word_row "${RIFT_WORD[$i]}")"
    done
    printf '  %s  %slinux/%s · github.com/kariztun/Rift%s\n' "$(header_pill "$PILL_VIO" "$vlab")" "$GRY" "$ARCH" "$RST"
  fi
}

page() { # title [subtitle]
  local vlab=${1:-INSTALLER} mlab=${2:-SINGLE-DAEMON}
  echo
  banner "$vlab" "$mlab"
  echo
}

# ---- Obsidian Pipeline: vertical connected stepper with live progress & step timings ----
SPIN_FR=(⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏)
CL_LABELS=(); CL_N=0; CL_DONE=0; CL_TITLE='Installing Rift'; CL_T0=0; CL_STEP_T0=0; CL_HAS_DL=1
DETAIL=''; ERRMSG=''; WARNINGS=()
dl_total_bytes() {
  [ -f "$TMP/hdr" ] || { echo 0; return 0; }
  awk 'tolower($1) == "content-length:" { v=$2 } END { gsub(/[^0-9]/, "", v); print v + 0 }' "$TMP/hdr" 2>/dev/null || echo 0
}
dl_cur_bytes() {
  [ -f "$1" ] || { echo 0; return 0; }
  stat -c %s "$1" 2>/dev/null || wc -c <"$1" 2>/dev/null || echo 0
}
pipe_head_line() {
  local done=$1 tot=$2 pct=0
  [ "$tot" -gt 0 ] && pct=$((done * 100 / tot))
  [ "$pct" -gt 100 ] && pct=100
  local t_plain; t_plain=$(strip_ansi "$CL_TITLE")
  local pad=$((30 - ${#t_plain})); [ "$pad" -lt 2 ] && pad=2
  printf '  %s◆%s  %s%s%s %s%3d%%%s' "$VIO_HI" "$RST" "$CL_TITLE" "$(rep ' ' "$pad")" "$(prog_bar "$done" "$tot" 20)" "$GRN$BOLD" "$pct" "$RST"
}
# Line offset of step idx relative to cursor parked right below the footer line.
# Layout when ANIM=1:
#   head_row   (1 line)  -> up = 2*CL_N + 2
#   │          (1 line)
#   step 0     (1 line)  -> up = 2*CL_N - 2*0
#   │          (1 line)
#   ...
#   step N-1   (1 line)  -> up = 2
#   ╰── ...    (1 line)  -> up = 1
cl_update_head() {
  [ "$ANIM" = 1 ] || return 0
  local up=$((CL_N * 2 + 2))
  printf '\e[%dA\r\e[K%s\e[%dB\r' "$up" "$(pipe_head_line "$CL_DONE" "$CL_N")" "$up"
}
cl_row() { # idx text : rewrite pipeline step idx in place
  local up=$((CL_N * 2 - $1 * 2))
  printf '\e[%dA\r\e[K%s\e[%dB\r' "$up" "$2" "$up"
}
cl_foot() { # text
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
cl_start() { # idx
  CL_STEP_T0=$(now_ms)
  [ "$ANIM" = 1 ] || return 0
  term_cols
  local idx=$1 label=${CL_LABELS[$1]} num max_d=$((TERM_COLS - 30))
  printf -v num '%02d' $((idx + 1))
  cur_hide
  (
    local i=0 t0=$SECONDS up=$((CL_N * 2 - idx * 2)) el extra cur tot pct cur_mb tot_mb
    while :; do
      el=$((SECONDS - t0)); extra=''
      if [ "$CL_HAS_DL" = 1 ] && [ "$idx" -eq 1 ] && [ -f "$TMP/rift" ]; then
        cur=$(dl_cur_bytes "$TMP/rift")
        tot=$(dl_total_bytes)
        if [ "$tot" -gt 0 ] && [ "$cur" -gt 0 ]; then
          pct=$((cur * 100 / tot)); [ "$pct" -gt 100 ] && pct=100
          cur_mb=$(awk -v b="$cur" 'BEGIN{printf "%.1f", b/1048576}')
          tot_mb=$(awk -v b="$tot" 'BEGIN{printf "%.1f", b/1048576}')
          extra=$(printf '%s%3d%% · %s/%s MB%s' "$SKY" "$pct" "$cur_mb" "$tot_mb" "$RST")
        elif [ "$cur" -gt 0 ]; then
          cur_mb=$(awk -v b="$cur" 'BEGIN{printf "%.1f", b/1048576}')
          extra="${SKY}${cur_mb} MB${RST}"
        fi
      fi
      if [ -z "$extra" ] && [ "$el" -ge 1 ]; then extra="${DIM}${el}s${RST}"; fi
      printf '\e[%dA\r\e[K  %s%s%s  %s%s%s  %s%-12s%s  %s\e[%dB\r' \
        "$up" "$VIO_HI" "${SPIN_FR[$i]}" "$RST" "$DIM" "$num" "$RST" "$BOLD" "$label" "$RST" "$extra" "$up"
      i=$(( (i+1) % 10 )); sleep 0.1
    done
  ) &
  SPIN_PID=$!
}
cl_end() { # idx rc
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
  if [ "$idx" -eq 2 ] && [ "$rc" -eq 0 ] && [ "$CL_HAS_DL" = 1 ]; then det_col="$GRN"; fi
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
run_step() { # idx fn : rc 0 ok, 2 skipped (fn returns 2), 3 interactive recovery hook, else abort
  local idx=$1 rc; DETAIL=''; ERRMSG=''
  cl_start "$idx"
  "$2"; rc=$?
  if [ "$rc" -eq 3 ]; then
    DETAIL="unreachable"
    cl_end "$idx" 1
    return 3
  fi
  cl_end "$idx" "$rc"
  if [ "$rc" -ne 0 ] && [ "$rc" -ne 2 ]; then echo; die "${ERRMSG:-step failed}"; fi
  return 0
}
pipeline_done() { # msg
  local tot_s
  tot_s=$(fmt_dur $(( $(now_ms) - CL_T0 )))
  cl_foot "$(printf '  %s╰──%s %sReady in %s · %s%s' "$DIM" "$RST" "$GRN" "$tot_s" "$1" "$RST")"
}

box() { # title lines... (rounded corners, dynamic width, vlen-safe truncation)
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
is_daemon_stale() {
  local pid; pid=$(systemctl show -p MainPID --value riftd.service 2>/dev/null)
  [ -n "$pid" ] && [ "$pid" != 0 ] && [[ "$(readlink "/proc/$pid/exe" 2>/dev/null)" == *"(deleted)"* ]]
}
wait_for_daemon_sock() {
  local i=0
  while [ "$i" -lt 40 ]; do
    [ -S "$RUN/daemon.sock" ] && return 0
    sleep 0.1
    i=$((i + 1))
  done
  return 1
}
panel_port_of() {
  [ -f "$CONF/panel.conf" ] || return 0
  sed -n 's/.*"port"[[:space:]]*:[[:space:]]*\([0-9]*\).*/\1/p; s/^[[:space:]]*port[[:space:]]*[:=][[:space:]]*\([0-9]*\).*/\1/p; s/^[[:space:]]*listen[[:space:]]*[:=][[:space:]]*[^:]*:\([0-9]*\).*/\1/p' "$CONF/panel.conf" 2>/dev/null | head -1
}

usage() {
  cat <<'EOF'
Rift installer
Usage: bash install.sh [options]

Options:
  --version vX.Y.Z   Install that specific release instead of the latest
  --force            Reinstall even when the same version is already installed
  --daemon           Switch existing per-unit tunnels to single-daemon mode (riftd.service)
  --per-unit         Keep per-unit services (rift@.service) instead of single-daemon on fresh installs
  --uninstall        Stop all tunnels and remove Rift from this server
  -h, --help         Show this help screen

Environment:
  RIFT_PROXY=https://ghproxy.net/   Proxy prefix for GitHub downloads (when github.com is filtered; trust-on-first-use)
  RIFT_CURL_PROXY=socks5h://...     HTTP/SOCKS5 proxy passed to curl -x for GitHub downloads and tag resolution
  RIFT_OFFLINE_DIR=/path/to/dir     Directory containing an unpacked offline release bundle
  RIFT_REPO=owner/name              Fork or repository to install from (default: kariztun/rift)
  RIFT_SIG_PUB=/path/to/pub.pem     Alternative release-signing public key (for custom forks)
  RIFT_SKIP_CHECKSUM=1              Install local dist/ binary without a checksum file
  RIFT_NO_ANIM=1                    Disable animations and spinners
  NO_COLOR=1                       Disable colored ANSI formatting
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || die "--version needs a value (example: --version v2.10.2)"; VERSION=$2; shift 2 ;;
    --force) FORCE=1; shift ;;
    --daemon) DAEMON_MODE=1; shift ;;
    --per-unit) PER_UNIT_MODE=1; shift ;;
    --uninstall) MODE=uninstall; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown option $1 (see --help)" ;;
  esac
done

save_side() { # kharej|iran : the manager reads it so it never asks again (key "side" in its settings file)
  mkdir -p "$CONF"; touch "$CONF/.manager.conf"; chmod 600 "$CONF/.manager.conf"
  sed -i '/^side=/d' "$CONF/.manager.conf"; echo "side=$1" >>"$CONF/.manager.conf"
}
tunnel_list() { local f b; for f in "$CONF"/*.yml; do [ -e "$f" ] || continue; b=${f##*/}; echo "${b%.yml}"; done; }

# ======================================================================================
#  Uninstall
# ======================================================================================
uninstall() {
  local list=() n u a
  while IFS= read -r n; do [ -n "$n" ] && list+=("$n"); done < <(tunnel_list)
  page "Uninstall Rift"
  if [ "${#list[@]}" -gt 0 ]; then
    echo "  These tunnels will be stopped and deleted:"
    echo
    for n in "${list[@]}"; do
      u="${GRY}stopped${RST}"; systemctl is-active -q "rift@$n" 2>/dev/null && u="${GRN}running${RST}"
      printf '    %-18s %s\n' "$n" "$u"
    done
    echo
  else
    hint "No tunnels configured."
    echo
  fi
  if [ "${RIFT_YES:-0}" != 1 ] && [ -t 0 ]; then
    printf '  %s?%s Stop all tunnel services and remove Rift? %s[y/N]%s ' "$CYN" "$RST" "$GRY" "$RST"
    IFS= read -rsn1 a || a=n; echo
    case "$a" in y|Y) ;; *) warn "Uninstall cancelled. Nothing was changed."; exit 0 ;; esac
  fi
  echo
  ok "Stopped and disabled the tunnel units"
  for u in $(systemctl list-units --all --plain --no-legend 'rift@*' 2>/dev/null | awk '{print $1}'); do
    systemctl disable --now "$u" >/dev/null 2>&1 || true
  done
  systemctl disable --now riftd.service >/dev/null 2>&1 || true
  systemctl disable --now rift-heal.timer >/dev/null 2>&1 || true
  systemctl disable --now rift-auto-optimize.timer >/dev/null 2>&1 || true
  systemctl disable --now rift-panel.service >/dev/null 2>&1 || true

  ok "Removed the unit files"
  rm -f "$UNIT" "$DAEMON_UNIT" /etc/systemd/system/rift-heal.service /etc/systemd/system/rift-heal.timer /etc/systemd/system/rift-auto-optimize.service /etc/systemd/system/rift-auto-optimize.timer /etc/systemd/system/rift-panel.service
  systemctl daemon-reload

  ok "Removed $BIN, $RPROBE_BIN and $MGR"
  rm -f "$BIN" "$BIN.prev" "$BIN.bak" "$BIN.new" "$RPROBE_BIN" "$RPROBE_BIN.prev" "$RPROBE_BIN.bak" "$RPROBE_BIN.new" "$MGR" "$MGR.new"

  if [ -d "$CONF" ]; then
    echo
    if [ "${RIFT_PURGE:-}" = 1 ]; then a=y
    elif [ -t 0 ]; then
      printf '  %s?%s Delete configuration directory %s (tunnel configs, keys, tokens)? %s[y/N]%s ' "$CYN" "$RST" "$CONF" "$GRY" "$RST"
      IFS= read -rsn1 a || a=n; echo
    else a=n; fi
    case "$a" in
      y|Y) rm -rf "$CONF"; ok "Deleted $CONF" ;;
      *) hint "Kept $CONF (configs and keys). Delete it by hand if you want." ;;
    esac
  fi
  echo
  ok "Rift is uninstalled."
}
if [ "$MODE" = uninstall ]; then uninstall; exit 0; fi

# ======================================================================================
#  Pre-flight Environment Detection & Validation
# ======================================================================================
detect_env() {
  case "$(uname -m)" in
    x86_64|amd64) ARCH=amd64 ;;
    aarch64|arm64) ARCH=arm64 ;;
    *) die "unsupported CPU architecture $(uname -m) (amd64 and arm64 supported only)" ;;
  esac
  NAME=rift-linux-$ARCH
  RPROBE_NAME=rift-rprobe-linux-$ARCH

  OS_DISTRO="Linux"
  if [ -f /etc/os-release ]; then
    OS_DISTRO=$(sed -n 's/^PRETTY_NAME="\{0,1\}\([^"]*\)"\{0,1\}/\1/p' /etc/os-release | head -n1)
  elif [ -f /etc/redhat-release ]; then
    OS_DISTRO=$(head -n1 /etc/redhat-release)
  elif [ -f /etc/debian_version ]; then
    OS_DISTRO="Debian $(cat /etc/debian_version)"
  fi
  [ -n "$OS_DISTRO" ] || OS_DISTRO="$(uname -s) $(uname -r)"

  RAM_TOTAL="$(awk '/MemTotal/{printf "%.1f GB", $2/1048576}' /proc/meminfo 2>/dev/null || free -m 2>/dev/null | awk '/Mem:/{printf "%.1f GB", $2/1024}' || echo "-")"
  SYSTEMD_VER="systemd $(systemctl --version 2>/dev/null | awk 'NR==1{print $2}')"
  [ "$SYSTEMD_VER" = "systemd " ] && SYSTEMD_VER="systemd (active)"
}
detect_env

if [ "$(id -u)" -ne 0 ]; then
  if [ -f "$HERE/install.sh" ]; then die "Administrator privileges required. Run as root: sudo bash install.sh"
  else die "Administrator privileges required. Run as root: sudo bash <(curl -fsSL https://raw.githubusercontent.com/$REPO/main/install.sh)"; fi
fi
command -v systemctl >/dev/null || die "systemd is required to manage Rift tunnel services"

CURL_RETRY_ALL=0
if command -v curl >/dev/null 2>&1 && curl --help all 2>&1 | grep -q -- '--retry-all-errors'; then
  CURL_RETRY_ALL=1
fi

NEW=''; OLD=''
fetch() { # url dest [hdr_file]
  local px=() ra=() hd=()
  [ -n "${RIFT_CURL_PROXY:-}" ] && px=(-x "$RIFT_CURL_PROXY")
  [ "$CURL_RETRY_ALL" = 1 ] && ra=(--retry-all-errors)
  [ -n "${3:-}" ] && hd=(-D "$3")
  if command -v curl >/dev/null; then
    curl -fsSL ${px[@]+"${px[@]}"} ${hd[@]+"${hd[@]}"} --retry 4 ${ra[@]+"${ra[@]}"} --connect-timeout 10 --max-time 300 -o "$2" "$PROXY$1"
  elif command -v wget >/dev/null; then
    wget -q -T 20 -t 4 -O "$2" "$PROXY$1"
  else
    return 127
  fi
}

resolve_tag() {
  local u px=()
  [ "$VERSION" = latest ] || { TAG=$VERSION; return 0; }
  command -v curl >/dev/null || return 1
  [ -n "${RIFT_CURL_PROXY:-}" ] && px=(-x "$RIFT_CURL_PROXY")
  u=$(curl -fsSL ${px[@]+"${px[@]}"} -o /dev/null -w '%{url_effective}' --connect-timeout 15 --max-time 30 "${PROXY}https://github.com/$REPO/releases/latest" 2>/dev/null) || return 1
  u=${u%/}; u=${u##*/}
  [[ "$u" =~ ^v[0-9]+\.[0-9]+ ]] || return 1
  TAG=$u
}
TAG=''; PREV_WARN=0; MGR_FROM_REL=0; FROM_DIST=0; LOCAL_SIG=0; DL_BASE=''
human_size() { awk -v b="$1" 'BEGIN{printf "%.1f MB", b/1048576}'; }

SIG_PUB=$(cat <<'PEM'
-----BEGIN PUBLIC KEY-----
MIIBojANBgkqhkiG9w0BAQEFAAOCAY8AMIIBigKCAYEA5tRPfUGFbJEpDqHTU7Go
EDuUbTPKcWOA1rH4oAFpbjZYyS9xtZSt7OPHg9cC2qOVvUgPqB+pSrEpjnjnsZCd
fGxoR8/U/ftJL1LnN42C2XXzJDpUsbYtFEeI1LKLHsmvIISwVFX1d2Pw3JQCMxNp
Nx0biCJizCT6wLmuhmt10AxP4ksxWS3rJ56bRonXRbVpBLlmovT0Bgq830fkYMbc
xlcDZsVmpeEvZ1CgJJC4FBfxJfft2NqAbGc1YQ6+zg+Bh7G4Vqzw1k+9T7P7BAID
UrcfO+DddsfpriqTh6Q+zLxoP2k79M5kbhpSKKYLNIgFR66lLjXoSa1LngFw2Bk+
H+K4fkc/xb0g7NHYG/buA1Lppon2URwte/bUoFS2o7T7jbCLMmZKVF6YgoYBb0IH
5jn/r3MjHVL6sSqoEurM5603qOv1h4QBz+DgrGywSUDZUX3BCsdxtQS5UPEFqnGw
7jzudXelVEu9wJYpM8c48EWClT9e2KhZ0asNhuRkqjvHAgMBAAE=
-----END PUBLIC KEY-----
PEM
)
[ -n "${RIFT_SIG_PUB:-}" ] && SIG_PUB=$(cat "$RIFT_SIG_PUB")

apply_proxy_input() { # classify mirror URL prefix vs curl -x proxy (handles IPv6, credentials, custom-port HTTPS mirrors)
  local v=${1:-}
  PROXY=''; RIFT_CURL_PROXY=''
  case "$v" in
    socks4://*|socks4a://*|socks5://*|socks5h://*)
      RIFT_CURL_PROXY=$v; PROXY='' ;;
    http://*)
      if [[ "$v" =~ ^http://([^/]*@)?(\[[0-9a-fA-F:]+\]|[^/:]+):[0-9]{1,5}/?$ ]]; then
        RIFT_CURL_PROXY=${v%/}; PROXY=''
      else
        PROXY="${v%/}/"
      fi ;;
    https://*)
      if [[ "$v" =~ ^https://[^/]*@ ]] || [[ "$v" =~ ^https://(127\.|localhost|\[::1\])(:[0-9]{1,5})?/?$ ]]; then
        RIFT_CURL_PROXY=${v%/}; PROXY=''
      else
        PROXY="${v%/}/"
      fi ;;
    *)
      if [[ "$v" =~ ^(\[[0-9a-fA-F:]+\]|[^/:]+):[0-9]{1,5}$ ]]; then
        RIFT_CURL_PROXY=$v; PROXY=''
      else
        PROXY="${v%/}/"
      fi ;;
  esac
}

unpack_offline_bundle() { # path -> sets HERE on success, else ERRMSG + rc 1
  local src=$1 dst="$TMP/offline" d
  [ "$src" = "/" ] || src=${src%/}
  if [ -d "$src" ]; then
    if [ -f "$src/$NAME" ] || [ -f "$src/dist/$NAME" ]; then
      HERE=$(cd "$src" 2>/dev/null && pwd) || HERE=$src
      return 0
    fi
    ERRMSG="no $NAME found in directory '$src'"
    return 1
  fi
  if [ -f "$src" ]; then
    command -v tar >/dev/null 2>&1 || { ERRMSG="tar is required to unpack '$src'"; return 1; }
    if tar -tf "$src" 2>/dev/null | grep -qE '(^/|(^|/)\.\.(/|$))'; then
      ERRMSG="refusing archive '$src' with unsafe paths"
      return 1
    fi
    rm -rf "$dst" && mkdir -p "$dst" || { ERRMSG="cannot create $dst"; return 1; }
    if tar -xzf "$src" -C "$dst" 2>/dev/null || tar -xf "$src" -C "$dst" 2>/dev/null; then
      if [ -f "$dst/$NAME" ] || [ -f "$dst/dist/$NAME" ]; then HERE=$dst; return 0; fi
      for d in "$dst"/*; do
        [ -d "$d" ] || continue
        if [ -f "$d/$NAME" ] || [ -f "$d/dist/$NAME" ]; then HERE=$d; return 0; fi
      done
    fi
    ERRMSG="could not unpack valid Rift bundle from '$src'"
    return 1
  fi
  ERRMSG="path not found: $src"
  return 1
}

# ======================================================================================
#  6-Stage Installation Pipeline
# ======================================================================================

# Stage 1: Architecture & Host Verification
step_stage1_verify_env() {
  command -v curl >/dev/null || command -v wget >/dev/null || [ -f "$HERE/dist/$NAME" ] || [ -f "$HERE/$NAME" ] || { ERRMSG="curl or wget is required to retrieve Rift"; return 1; }
  mkdir -p "$TMP" || { ERRMSG="cannot create temporary working directory"; return 1; }
  DETAIL="linux/$ARCH · $OS_DISTRO · $RAM_TOTAL · $SYSTEMD_VER"
}

# Stage 2: Binary Retrieval (native Go rift carries engine, daemon, manager, and web panel; rprobe ships alongside it)
step_stage2_retrieve_payload() {
  local base ldir=''
  HAS_RPROBE=0
  rm -f "$TMP/rprobe" "$TMP/rprobe.sum"
  if [ -f "$HERE/dist/$NAME" ]; then ldir="$HERE/dist"
  elif [ -f "$HERE/$NAME" ]; then ldir="$HERE"; fi
  if [ -n "$ldir" ]; then
    cp "$ldir/$NAME" "$TMP/rift" || { ERRMSG="cannot read $ldir/$NAME"; return 1; }
    if [ -f "$ldir/$RPROBE_NAME" ]; then
      cp "$ldir/$RPROBE_NAME" "$TMP/rprobe" || { ERRMSG="cannot read $ldir/$RPROBE_NAME"; return 1; }
      HAS_RPROBE=1
    fi
    if [ -f "$ldir/SHA256SUMS" ] && [ -f "$ldir/SHA256SUMS.sig" ]; then
      cp "$ldir/SHA256SUMS" "$TMP/SHA256SUMS" && cp "$ldir/SHA256SUMS.sig" "$TMP/SHA256SUMS.sig"
      LOCAL_SIG=1
      awk -v n="$NAME" '$2 == n || $2 == "*" n { print $1; exit }' "$ldir/SHA256SUMS" >"$TMP/sum"
      [ -s "$TMP/sum" ] || rm -f "$TMP/sum"
      if [ "$HAS_RPROBE" = 1 ]; then
        awk -v n="$RPROBE_NAME" '$2 == n || $2 == "*" n { print $1; exit }' "$ldir/SHA256SUMS" >"$TMP/rprobe.sum"
        [ -s "$TMP/rprobe.sum" ] || rm -f "$TMP/rprobe.sum"
      fi
      DETAIL="offline bundle (${ldir##*/}), $(human_size "$(stat -c %s "$TMP/rift")")"
    else
      [ -f "$ldir/$NAME.sha256" ] && cp "$ldir/$NAME.sha256" "$TMP/sum"
      [ "$HAS_RPROBE" = 1 ] && [ -f "$ldir/$RPROBE_NAME.sha256" ] && cp "$ldir/$RPROBE_NAME.sha256" "$TMP/rprobe.sum"
      FROM_DIST=1
      DETAIL="local build (${ldir##*/})"
    fi
    [ "$HAS_RPROBE" = 1 ] && DETAIL="$DETAIL + rprobe"
  elif [ -f "$HERE/go.mod" ] && command -v go >/dev/null; then
    (cd "$HERE" && timeout 900 sh build.sh "$ARCH") >"$TMP/build.log" 2>&1 || { ERRMSG="source build failed (see: sh build.sh)"; return 1; }
    cp "$HERE/dist/$NAME" "$TMP/rift"; cp "$HERE/dist/$NAME.sha256" "$TMP/sum"
    if [ -f "$HERE/dist/$RPROBE_NAME" ]; then
      cp "$HERE/dist/$RPROBE_NAME" "$TMP/rprobe"
      [ -f "$HERE/dist/$RPROBE_NAME.sha256" ] && cp "$HERE/dist/$RPROBE_NAME.sha256" "$TMP/rprobe.sum"
      HAS_RPROBE=1
    fi
    FROM_DIST=1
    DETAIL="compiled from source"
    [ "$HAS_RPROBE" = 1 ] && DETAIL="$DETAIL + rprobe"
  else
    resolve_tag || TAG=''
    if [ -n "$TAG" ]; then base="https://github.com/$REPO/releases/download/$TAG"
    else base="https://github.com/$REPO/releases/latest/download"; fi
    DL_BASE=$base
    rm -f "$TMP/rift" "$TMP/hdr" "$TMP/rprobe" "$TMP/rprobe.sum"
    if fetch "$base/$NAME" "$TMP/rift" "$TMP/hdr"; then
      fetch "$base/$NAME.sha256" "$TMP/sum" || { ERRMSG="could not download checksum file"; return 1; }
      DETAIL="release ${TAG:-latest} · $(human_size "$(stat -c %s "$TMP/rift")")"
      if fetch "$base/$RPROBE_NAME" "$TMP/rprobe"; then
        fetch "$base/$RPROBE_NAME.sha256" "$TMP/rprobe.sum" || { ERRMSG="could not download rprobe checksum file"; return 1; }
        HAS_RPROBE=1
        DETAIL="$DETAIL + rprobe"
      else
        rm -f "$TMP/rprobe" "$TMP/rprobe.sum"
        HAS_RPROBE=0
        WARNINGS+=("rprobe asset ($RPROBE_NAME) not found in release; continuing without rprobe")
      fi
    else
      ERRMSG="could not reach github.com (use an offline bundle via 'rift bundle $ARCH' on the exit server, or set RIFT_PROXY / RIFT_CURL_PROXY)"
      return 3
    fi
  fi
}

# Stage 3: Cryptographic Signature & SHA-256 Verification
step_verify_sig() {
  local got=$1 sums="$TMP/SHA256SUMS" sig="$TMP/SHA256SUMS.sig" pub="$TMP/sigpub.pem"
  [ "$FROM_DIST" = 1 ] && { DETAIL="$DETAIL · local build (unsigned)"; return 0; }
  if ! command -v openssl >/dev/null 2>&1; then
    ERRMSG="openssl is required to verify the release signature (install openssl and retry)"; return 1
  fi
  if [ "$LOCAL_SIG" != 1 ]; then
    if ! fetch "$DL_BASE/SHA256SUMS" "$sums" || ! fetch "$DL_BASE/SHA256SUMS.sig" "$sig"; then
      ERRMSG="release signature not available; refusing to install unverified (use a local dist/ build)"; return 1
    fi
  fi
  printf '%s\n' "$SIG_PUB" > "$pub"
  if ! openssl dgst -sha256 -verify "$pub" -signature "$sig" "$sums" >/dev/null 2>&1; then
    ERRMSG="release RSA signature failed verification (download tampered with)"; return 1
  fi
  grep -Eqx -- "${got} [ *]${NAME}" "$sums" || { ERRMSG="binary hash missing from signed SHA256SUMS"; return 1; }
  DETAIL="RSA-SHA256 verified · $DETAIL"
}

step_stage3_verify_crypto() {
  local want got rgot rwant
  got=$(sha256sum "$TMP/rift" | awk '{print $1}')
  if [ -f "$TMP/sum" ]; then
    want=$(awk '{print $1}' "$TMP/sum")
    [ "$want" = "$got" ] || { ERRMSG="checksum mismatch (want $want, got $got)"; return 1; }
    DETAIL="sha256 ${got:0:8}"
  else
    if [ "${RIFT_SKIP_CHECKSUM:-0}" != 1 ]; then
      ERRMSG="no checksum file found (include SHA256SUMS + SHA256SUMS.sig or .sha256 next to $NAME, or set RIFT_SKIP_CHECKSUM=1)"; return 1
    fi
    DETAIL="checksum skipped (RIFT_SKIP_CHECKSUM=1)"
  fi
  step_verify_sig "$got" || return 1
  if [ "$HAS_RPROBE" = 1 ]; then
    rgot=$(sha256sum "$TMP/rprobe" | awk '{print $1}')
    if [ -f "$TMP/rprobe.sum" ]; then
      rwant=$(awk '{print $1}' "$TMP/rprobe.sum")
      [ "$rwant" = "$rgot" ] || { ERRMSG="rprobe checksum mismatch (want $rwant, got $rgot)"; return 1; }
    elif [ "${RIFT_SKIP_CHECKSUM:-0}" != 1 ]; then
      ERRMSG="no checksum file found for $RPROBE_NAME (set RIFT_SKIP_CHECKSUM=1 to bypass)"; return 1
    fi
    if [ "$FROM_DIST" != 1 ]; then
      grep -Eqx -- "${rgot} [ *]${RPROBE_NAME}" "$TMP/SHA256SUMS" || { ERRMSG="rprobe hash missing from signed SHA256SUMS"; return 1; }
    fi
    chmod 755 "$TMP/rprobe"
  fi
  chmod 755 "$TMP/rift"
  NEW=$("$TMP/rift" -version 2>&1 | awk '{print $2; exit}')
  [ -n "$NEW" ] || { ERRMSG="retrieved binary failed execution on this host"; return 1; }
}

# Stage 4: Binary & Permission Installation
step_stage4_install_binaries() {
  [ -x "$BIN" ] && OLD=$("$BIN" -version 2>/dev/null | awk '{print $2; exit}')
  if [ "$OLD" = "$NEW" ] && [ "$FORCE" = 0 ]; then
    ln -sf "$BIN" "$MGR" 2>/dev/null || true
    if [ "$HAS_RPROBE" = 1 ] && [ ! -x "$RPROBE_BIN" ]; then
      install -m 755 "$TMP/rprobe" "$RPROBE_BIN.new" && mv -f "$RPROBE_BIN.new" "$RPROBE_BIN" || { ERRMSG="cannot write $RPROBE_BIN"; return 1; }
      if command -v setcap >/dev/null 2>&1; then
        setcap -r "$RPROBE_BIN" 2>/dev/null || true
      fi
      DETAIL="$NEW current (+ rprobe installed)"
    else
      DETAIL="$NEW current"
    fi
    return 2
  fi

  if [ -x "$BIN" ]; then
    if cp -f "$BIN" "$BIN.prev.tmp" && mv -f "$BIN.prev.tmp" "$BIN.prev"; then :
    else rm -f "$BIN.prev.tmp"; PREV_WARN=1; fi
  fi

  install -m 755 "$TMP/rift" "$BIN.new" && mv -f "$BIN.new" "$BIN" || { ERRMSG="cannot write $BIN"; return 1; }
  # No file capabilities: on a mode-755 binary they would give every local user raw sockets through rift. The
  # systemd unit grants what the service needs; clear any left by an older installer.
  if command -v setcap >/dev/null 2>&1; then
    setcap -r "$BIN" 2>/dev/null || true
  fi

  local now; now=$("$BIN" -version 2>/dev/null | awk '{print $2; exit}')
  [ "$now" = "$NEW" ] || { ERRMSG="$BIN reports ${now:-nothing} after installing $NEW"; return 1; }

  if [ "$HAS_RPROBE" = 1 ]; then
    if [ -x "$RPROBE_BIN" ]; then
      if cp -f "$RPROBE_BIN" "$RPROBE_BIN.prev.tmp" && mv -f "$RPROBE_BIN.prev.tmp" "$RPROBE_BIN.prev"; then :
      else rm -f "$RPROBE_BIN.prev.tmp"; fi
    fi
    install -m 755 "$TMP/rprobe" "$RPROBE_BIN.new" && mv -f "$RPROBE_BIN.new" "$RPROBE_BIN" || { ERRMSG="cannot write $RPROBE_BIN"; return 1; }
    if command -v setcap >/dev/null 2>&1; then
      setcap -r "$RPROBE_BIN" 2>/dev/null || true
    fi
  fi

  # Replace legacy bash rift-manager with a symlink to native Go rift so existing muscle memory and cron jobs keep working.
  ln -sf "$BIN" "$MGR" || { ERRMSG="cannot link $MGR -> $BIN"; return 1; }
  if [ "$HAS_RPROBE" = 1 ]; then
    DETAIL="$NEW (rift + rprobe) -> ${BIN%/*}"
  else
    DETAIL="$NEW -> ${BIN%/*}"
  fi
}

# Stage 5: Systemd Service Unit Generation
step_stage5_systemd_setup() {
  mkdir -p "$CONF" && chmod 700 "$CONF"
  mkdir -p "$RUN" && chmod 755 "$RUN"
  cat >"$TMP/unit" <<'EOF'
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
# Ambient capabilities: CAP_NET_RAW (ICMP & raw sockets), CAP_NET_ADMIN (TCP_REPAIR & pacing), CAP_NET_BIND_SERVICE (privileged ports)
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
# -state-dir may point at tmpfs (/run/rift, the documented value). RuntimeDirectory creates it writable
# inside the ProtectSystem=strict sandbox; Preserve keeps it across a unit restart (the multi-instance template
# shares the path) and ReadWritePaths is kept for the legacy /etc/rift state next to configs.
RuntimeDirectory=rift
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
ReadWritePaths=/etc/rift /run/rift
# iptables before 1.8 (Debian 10, Ubuntu 20.04) locks this file and does nothing when it cannot (ptcp, gre-tcp, ipip-tcp)
ExecStartPre=+-/usr/bin/touch /run/xtables.lock
ReadWritePaths=-/run/xtables.lock

[Install]
WantedBy=multi-user.target
EOF
  sed -i "s|^ExecStart=.*|ExecStart=$BIN -config $CONF/%i.yml|" "$TMP/unit"
  if ! cmp -s "$TMP/unit" "$UNIT" 2>/dev/null; then
    install -m 644 "$TMP/unit" "$UNIT" || { ERRMSG="cannot write $UNIT"; return 1; }
  fi

  cat >"$TMP/daemon_unit" <<'EOF'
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
# iptables before 1.8 (Debian 10, Ubuntu 20.04) locks this file and does nothing when it cannot (ptcp, gre-tcp, ipip-tcp)
ExecStartPre=+-/usr/bin/touch /run/xtables.lock
ReadWritePaths=-/run/xtables.lock

[Install]
WantedBy=multi-user.target
EOF
  sed -i "s|^ExecStart=.*|ExecStart=$BIN -daemon -conf-dir $CONF -run-dir $RUN -sock $RUN/daemon.sock|" "$TMP/daemon_unit"
  sed -i "s|^ReadWritePaths=/.*|ReadWritePaths=$CONF $RUN|" "$TMP/daemon_unit"
  if ! cmp -s "$TMP/daemon_unit" "$DAEMON_UNIT" 2>/dev/null; then
    install -m 644 "$TMP/daemon_unit" "$DAEMON_UNIT" || { ERRMSG="cannot write $DAEMON_UNIT"; return 1; }
  fi

  # Migrate existing heal/retest units from bash rift-manager to native Go rift.
  for uf in /etc/systemd/system/rift-heal.service /etc/systemd/system/rift-bondretest-*.service; do
    if [ -f "$uf" ] && grep -q '/usr/local/bin/rift-manager' "$uf" 2>/dev/null; then
      sed -i "s|/usr/local/bin/rift-manager|$BIN|g" "$uf"
    fi
  done

  systemctl daemon-reload || { ERRMSG="systemctl daemon-reload failed"; return 1; }

  # Single-daemon is the default for fresh installs (unless --per-unit). Upgrades of existing per-unit servers
  # keep rift@* running with zero downtime unless --daemon is explicitly passed.
  local active_per_unit=0 active_daemon=0
  if systemctl list-units --plain --no-legend --state=active 'rift@*.service' 2>/dev/null | grep -q .; then
    active_per_unit=1
  fi
  if systemctl is-active -q riftd.service 2>/dev/null; then
    active_daemon=1
  fi
  if [ "${RIFT_REQUIRE_SANDBOX:-0}" = 1 ]; then
    DETAIL="skipped (sandbox)"
    return 2
  elif [ "$DAEMON_MODE" = 1 ]; then
    "$BIN" daemon enable >/dev/null 2>&1 || WARNINGS+=("daemon migration failed; run: rift daemon enable")
    DETAIL="riftd.service active (single-daemon)"
  elif [ "$active_daemon" = 1 ]; then
    if is_daemon_stale || [ "$OLD" != "$NEW" ] || [ "$FORCE" = 1 ]; then
      systemctl restart riftd.service >/dev/null 2>&1 || WARNINGS+=("riftd.service reload failed; run: rift daemon restart")
      wait_for_daemon_sock || true
      DETAIL="riftd.service reloaded (v$NEW)"
    else
      DETAIL="riftd.service active (v$NEW)"
    fi
  elif [ "$active_per_unit" = 0 ] && [ "$PER_UNIT_MODE" = 0 ]; then
    systemctl enable --now riftd.service >/dev/null 2>&1 || true
    wait_for_daemon_sock || true
    DETAIL="riftd.service enabled & active"
  else
    local reloaded=0 u
    while IFS= read -r u; do
      [ -n "$u" ] || continue
      if is_stale "$u"; then
        systemctl restart "rift@$u" >/dev/null 2>&1 && reloaded=$((reloaded + 1)) || true
      fi
    done < <(tunnel_list)
    if [ "$reloaded" -gt 0 ]; then
      DETAIL="$reloaded tunnel(s) reloaded (v$NEW)"
    else
      DETAIL="rift@.service active (per-unit)"
    fi
  fi
  if [ "${RIFT_REQUIRE_SANDBOX:-0}" != 1 ] && systemctl is-active -q rift-panel.service 2>/dev/null; then
    systemctl restart rift-panel.service >/dev/null 2>&1 || true
  fi
}

# Stage 6: Kernel Network Tuning (bbr, fq and large socket buffers; rift boost --undo opts out)
# Field 2026-11-08: an untuned Iran VPS (cubic, pfifo_fast, 212 KB buffers) moved 7 MB/s up over 16 raw TCP
# connections, 68 MB/s after boost; the tunnel's upload went from 49 to 66 MB/s.
is_container_host() {
  [ -f /.dockerenv ] || [ -f /run/.containerenv ] || [ -f /proc/user_beancounters ] && return 0
  command -v systemd-detect-virt >/dev/null 2>&1 && systemd-detect-virt --container -q 2>/dev/null && return 0
  [ ! -w /proc/sys/net/ipv4/tcp_congestion_control ] && return 0
  return 1
}
step_stage6_kernel_boost() {
  local cc qdisc
  if [ "$(uname -s)" != Linux ] || [ "$(id -u)" -ne 0 ] || [ "${RIFT_REQUIRE_SANDBOX:-0}" = 1 ]; then
    DETAIL="skipped (sandbox)"
    return 2
  fi
  if [ -f "$CONF/.boost-off" ]; then
    DETAIL="opted out (boost --undo)"
    return 2
  fi
  if is_container_host; then
    DETAIL="skipped (container)"
    return 2
  fi
  "$BIN" boost auto >/dev/null 2>&1 || true
  cc=$(cat /proc/sys/net/ipv4/tcp_congestion_control 2>/dev/null || echo "")
  qdisc=$(cat /proc/sys/net/core/default_qdisc 2>/dev/null || echo "")
  DETAIL="${cc:-bbr} · ${qdisc:-fq} · 64 MB buffers"
  return 0
}

prompt_download_recovery() { # interactive recovery when GitHub is blocked
  local ans
  echo
  err "Could not reach github.com"
  echo
  hint "If GitHub is blocked on this server:"
  hint "  1. Enter a mirror or proxy URL (https://ghproxy.net/ or socks5h://127.0.0.1:1080)"
  hint "  2. Enter a path to an offline bundle (.tar.gz or directory)"
  hint "  3. Press Enter to exit and build one on the exit server:"
  hint "     rift bundle $ARCH  &&  scp rift-offline-$ARCH.tar.gz root@IRAN_IP:/root/"
  echo
  printf '  %s?%s Proxy, mirror, or bundle path %s[Enter to exit]%s: ' "$CYN" "$RST" "$GRY" "$RST"
  IFS= read -r ans || ans=''
  [ -n "$ans" ] || return 1
  if [ -e "$ans" ]; then
    unpack_offline_bundle "$ans" || { err "$ERRMSG"; return 1; }
  else
    apply_proxy_input "$ans"
  fi
  LOCAL_SIG=0; FROM_DIST=0; MGR_FROM_REL=0; HAS_RPROBE=0; DL_BASE=''; TAG=''
  rm -f "$TMP/rift" "$TMP/sum" "$TMP/rprobe" "$TMP/rprobe.sum" "$TMP/mgr" "$TMP/hdr" "$TMP/SHA256SUMS" "$TMP/SHA256SUMS.sig"
  return 0
}

# ======================================================================================
#  Main Execution
# ======================================================================================
TMP=$(mktemp -d)
init_ver_pill="INSTALLER"
if [ "$VERSION" != latest ]; then
  init_ver_pill="v${VERSION#v}"
elif [ -x "$BIN" ]; then
  _cv=$("$BIN" -version 2>/dev/null | awk '{print $2; exit}')
  [ -n "$_cv" ] && init_ver_pill="v${_cv#v}"
fi
init_mode_pill="SINGLE-DAEMON"
[ "$PER_UNIT_MODE" = 1 ] && init_mode_pill="PER-UNIT"
if [ -x "$BIN" ]; then
  CL_TITLE="${BOLD}Deploying Rift${RST}"
else
  CL_TITLE="${BOLD}Installing Rift${RST}"
fi
page "$init_ver_pill" "$init_mode_pill"
CL_HAS_DL=1
cl_init \
  "Environment" \
  "Release" \
  "Signature" \
  "Binaries" \
  "Daemon" \
  "Kernel"

run_step 0 step_stage1_verify_env
if ! run_step 1 step_stage2_retrieve_payload; then
  if [ -t 0 ] && [ -t 1 ] && [ "${RIFT_YES:-0}" != 1 ]; then
    while :; do
      prompt_download_recovery || exit 1
      echo
      CL_HAS_DL=1
      cl_init \
        "Release" \
        "Signature" \
        "Binaries" \
        "Daemon" \
        "Kernel"
      if run_step 0 step_stage2_retrieve_payload; then
        run_step 1 step_stage3_verify_crypto
        run_step 2 step_stage4_install_binaries
        run_step 3 step_stage5_systemd_setup
        run_step 4 step_stage6_kernel_boost
        break
      fi
    done
  else
    echo; die "${ERRMSG:-download failed}"
  fi
else
  run_step 2 step_stage3_verify_crypto
  run_step 3 step_stage4_install_binaries
  run_step 4 step_stage5_systemd_setup
  run_step 5 step_stage6_kernel_boost
fi
pipeline_done "all services on v${NEW#v}"
echo

for _w in ${WARNINGS[@]+"${WARNINGS[@]}"}; do warn "$_w"; done
if [ "$PREV_WARN" = 1 ]; then
  warn "Could not create $BIN.prev backup copy. Rollback keeps the previous copy, if any."
fi
if [ "${#WARNINGS[@]}" -gt 0 ] || [ "$PREV_WARN" = 1 ]; then echo; fi

# ---- web panel (auto-enabled on fresh install over HTTP on a random port; set RIFT_PANEL=0 to opt out) ----
if [ "${RIFT_FROM_MANAGER:-0}" != 1 ] && [ "${RIFT_REQUIRE_SANDBOX:-0}" != 1 ] && [ "${RIFT_PANEL:-1}" != 0 ] && [ ! -f "$CONF/panel.conf" ] && command -v systemctl >/dev/null 2>&1; then
  panel_args=(on --http --setup)
  [ -n "${RIFT_PANEL_DOMAIN:-}" ] && panel_args=(on --domain "$RIFT_PANEL_DOMAIN" --setup)
  if [ -t 0 ] && [ -t 1 ] && [ "${RIFT_YES:-0}" != 1 ]; then
    RIFT_INSTALL_HANDOFF=1 "$BIN" panel "${panel_args[@]}" || warn "Web panel could not start (rift panel on)."
  elif [ -t 1 ] && [ -r /dev/tty ] && [ "${RIFT_YES:-0}" != 1 ]; then
    RIFT_INSTALL_HANDOFF=1 "$BIN" panel "${panel_args[@]}" </dev/tty || warn "Web panel could not start (rift panel on)."
  else
    NONINTERACTIVE=1 "$BIN" panel "${panel_args[@]}" || warn "Web panel could not start (rift panel on)."
  fi
  echo
fi

# ---- summary & post-install status card ----
# Configs kept by an uninstall ("keep /etc/rift") come back with units that are disabled and a panel whose unit is
# gone: start them again, or the reinstall looks done while nothing runs (field report 2026-12-04).
is_hidden() { # the pairing link, auto helpers and reverse companions: never counted or listed as tunnels
  [ -e "$CONF/$1.link" ] || [ -e "$CONF/$1.autoext" ] || { [ "${1%-r}" != "$1" ] && [ -e "$CONF/${1%-r}.yml" ]; }
}
if [ -z "${OLD:-}" ] && [ "$(id -u)" -eq 0 ] && [ "${RIFT_REQUIRE_SANDBOX:-0}" != 1 ]; then
  kept=0
  if systemctl is-active -q riftd.service 2>/dev/null; then
    need_start=0
    pre_active=' '
    while IFS= read -r _dn; do
      [ -n "$_dn" ] && pre_active="$pre_active$_dn "
    done < <("$BIN" daemon status 2>/dev/null | awk '$2 == "active" { print $1 }')
    while IFS= read -r n; do
      [ -n "$n" ] || continue
      case "$pre_active" in *" $n "*) continue ;; esac
      need_start=1
      break
    done < <(tunnel_list)
    if [ "$need_start" = 1 ]; then
      "$BIN" start-all >/dev/null 2>&1 || true
      post_active=' '
      while IFS= read -r _dn; do
        [ -n "$_dn" ] && post_active="$post_active$_dn "
      done < <("$BIN" daemon status 2>/dev/null | awk '$2 == "active" { print $1 }')
      while IFS= read -r n; do
        [ -n "$n" ] || continue
        case "$pre_active" in *" $n "*) continue ;; esac
        case "$post_active" in *" $n "*) is_hidden "$n" || kept=$((kept+1)) ;; esac
      done < <(tunnel_list)
    fi
  else
    while IFS= read -r n; do
      [ -n "$n" ] || continue
      systemctl is-enabled -q "rift@$n" 2>/dev/null && continue
      systemctl --quiet enable --now "rift@$n" >/dev/null 2>&1 && { is_hidden "$n" || kept=$((kept+1)); }
    done < <(tunnel_list)
  fi
  said=0
  [ "$kept" -gt 0 ] && ok "Started $kept tunnel$([ "$kept" = 1 ] || echo s) kept from the last install" && said=1
  if [ -f "$CONF/panel.conf" ] && ! systemctl is-enabled -q rift-panel 2>/dev/null; then
    "$BIN" panel on >/dev/null 2>&1 && ok "Web panel is back on at its old address (rift panel url shows it)" && said=1
  fi
  [ "$said" = 1 ] && echo
fi
total=0; running=0
daemon_running=0
daemon_up_names=' '
if command -v systemctl >/dev/null 2>&1 && systemctl is-active -q riftd.service 2>/dev/null; then
  daemon_running=1
  while IFS= read -r _dn; do
    [ -n "$_dn" ] && daemon_up_names="$daemon_up_names$_dn "
  done < <("$BIN" daemon status 2>/dev/null | awk '$2 == "active" { print $1 }')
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

prev=''; [ -x "$BIN.prev" ] && prev=$("$BIN.prev" -version 2>/dev/null | awk '{print $2; exit}')
if [ -n "$OLD" ] && [ "$OLD" = "$NEW" ] && [ "$FORCE" = 0 ]; then
  title="UP TO DATE · v${NEW#v}"
elif [ -n "$OLD" ] && [ "$OLD" = "$NEW" ]; then
  title="REINSTALLED · v${NEW#v}"
elif [ -n "$OLD" ]; then
  title="UPGRADED · v${OLD#v} → v${NEW#v}"
else
  title="INSTALLED · v${NEW#v}"
fi

mode_label="per-unit"
[ "$daemon_running" = 1 ] && mode_label="riftd (single)"
bin_label="rift"
[ -x "$RPROBE_BIN" ] && bin_label="rift + rprobe"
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
    exec "$BIN" </dev/tty
  fi
else
  printf '  %s●%s  Ready. Run %srift%s anytime to open the CLI.\n' "$GRN" "$RST" "$BOLD$VIO_HI" "$RST"
fi
