#!/bin/sh
# Capture a real Chromium window (including browser chrome and address bar)
# from the sandbox X11 display, and verify the result before publishing it.
#
# Usage:
#   artex-browser-window-shot --self-test
#   artex-browser-window-shot <output.png> [mcp-pidfile]
#
# When mcp-pidfile is given only windows owned by that process tree are
# accepted, so parallel workers sharing one sandbox display can never capture
# each other's browser. Without it (manual debugging) the largest visible
# Chromium window on the display is used instead.
#
# Env:
#   ARTEX_SHOT_WINDOW_SIZE=1440x900  optional legacy resize before capture
#   ARTEX_SHOT_EXPECT_TITLE=<title>  prefer the window whose title matches the
#                                    page title read by the caller
#   ARTEX_SHOT_REFERENCE=<png>       page-only screenshot used to reject a
#                                    blank or wrong window (optional)
#   ARTEX_SHOT_PRETTY_JSON=1         tick Chromium's JSON "Pretty-print" box
#                                    before capture (only set for a compact
#                                    application/json document)
#   ARTEX_SHOT_PRETTY_JSON_X/Y       optional click point inside the window
set -eu

wait_for_display() {
  _display="${DISPLAY:-:99}"
  _i=0
  while [ "$_i" -lt 100 ]; do
    if xdpyinfo -display "$_display" >/dev/null 2>&1; then
      return 0
    fi
    _i=$((_i + 1))
    sleep 0.1
  done
  return 1
}

if [ "${1:-}" = "--self-test" ]; then
  command -v xdotool >/dev/null 2>&1 || exit 4
  command -v import >/dev/null 2>&1 || exit 5
  command -v identify >/dev/null 2>&1 || exit 8
  command -v compare >/dev/null 2>&1 || exit 9
  command -v flock >/dev/null 2>&1 || exit 10
  wait_for_display || exit 6
  exit 0
fi

out="${1:?usage: artex-browser-window-shot <output.png> [mcp-pidfile]}"
pidfile="${2:-}"
mkdir -p "$(dirname "$out")"

# One X display is shared by every MCP client in this sandbox. Serialize the
# raise+capture window so worker A cannot activate its browser in the middle
# of worker B's capture.
exec 9>/tmp/.artex-shot.lock
flock -w 20 9 || { echo "artex-browser-window-shot: display capture lock timeout" >&2; exit 11; }

# Playwright launches Chromium below the MCP node process; the browser process
# owns the X11 window (_NET_WM_PID). Walk the whole subtree.
descendants() {
  _parent="$1"
  for _child in $(pgrep -P "$_parent" 2>/dev/null || true); do
    printf '%s\n' "$_child"
    descendants "$_child"
  done
}

window_dims() {
  xwininfo -id "$1" 2>/dev/null | awk '
    /Width:/  { w = $2 }
    /Height:/ { h = $2 }
    END { if (w == "" || h == "") exit 1; print w, h }'
}

window_is_normal() {
  _type="$(xprop -id "$1" _NET_WM_WINDOW_TYPE 2>/dev/null || true)"
  case "$_type" in
    ""|*"not found"*|*NORMAL*) return 0 ;;
    *) return 1 ;;
  esac
}

window_title() {
  _t="$(xprop -id "$1" -notype _NET_WM_NAME 2>/dev/null | sed -n 's/^_NET_WM_NAME = "\(.*\)"$/\1/p' || true)"
  if [ -z "$_t" ]; then
    _t="$(xprop -id "$1" -notype WM_NAME 2>/dev/null | sed -n 's/^WM_NAME = "\(.*\)"$/\1/p' || true)"
  fi
  printf '%s' "$_t"
}

window_title_matches() {
  _have="$(window_title "$1")"
  [ "$_have" = "$2" ] && return 0
  case "$_have" in
    "$2 - "*) return 0 ;;
  esac
  return 1
}

emit_candidate() {
  _dims="$(window_dims "$1" || true)"
  [ -n "$_dims" ] || return 0
  _w="${_dims% *}"
  _h="${_dims#* }"
  case "$_w" in ''|*[!0-9]*) return 0 ;; esac
  case "$_h" in ''|*[!0-9]*) return 0 ;; esac
  [ "$_w" -ge 300 ] || return 0
  [ "$_h" -ge 200 ] || return 0
  window_is_normal "$1" || return 0
  printf '%s %s\n' "$((_w * _h))" "$1"
}

# Print "area wid" for every visible, normally-typed window large enough to be
# a real browser window and owned by the given PID subtree (or every Chromium
# window when no pidfile is available for manual debugging).
candidate_windows() {
  _pid="$1"
  if [ -n "$_pid" ]; then
    for _owner in $_pid $(descendants "$_pid"); do
      for _id in $(xdotool search --onlyvisible --pid "$_owner" 2>/dev/null || true); do
        emit_candidate "$_id"
      done
    done
  else
    for _id in $(xdotool search --onlyvisible --class chromium 2>/dev/null || true); do
      emit_candidate "$_id"
    done
  fi
}

# Print "<wid> <title-verified>" for the best candidate. A title match wins;
# otherwise the largest normal window is returned with title-verified=0.
pick_window() {
  _pid="$1"
  _want="$2"
  _all="$(candidate_windows "$_pid" | sort -rn)"
  [ -n "$_all" ] || return 1
  if [ -n "$_want" ]; then
    _match=""
    while read -r _area _id; do
      [ -n "$_id" ] || continue
      if window_title_matches "$_id" "$_want"; then
        _match="$_id"
        break
      fi
    done <<EOF
$_all
EOF
    if [ -n "$_match" ]; then
      printf '%s 1\n' "$_match"
      return 0
    fi
    printf '%s 0\n' "$(printf '%s\n' "$_all" | head -n 1 | awk '{ print $2 }')"
    return 0
  fi
  printf '%s 0\n' "$(printf '%s\n' "$_all" | head -n 1 | awk '{ print $2 }')"
}

mcp_pid=""
if [ -n "$pidfile" ]; then
  if [ -r "$pidfile" ]; then
    mcp_pid="$(tr -dc '0-9' <"$pidfile" 2>/dev/null || true)"
  fi
  if [ -z "$mcp_pid" ]; then
    echo "artex-browser-window-shot: unusable pid file $pidfile" >&2
    exit 2
  fi
fi

want_title="$(printf '%s' "${ARTEX_SHOT_EXPECT_TITLE:-}" | tr -d '\r\n')"

wid=""
title_verified=0
fallback=""
i=0
while [ "$i" -lt 40 ]; do
  picked="$(pick_window "$mcp_pid" "$want_title" 2>/dev/null || true)"
  picked_wid="${picked%% *}"
  picked_ok="${picked##* }"
  case "$picked_wid" in
    ''|*[!0-9]*) ;;
    *)
      if [ "$picked_ok" = "1" ]; then
        wid="$picked_wid"
        title_verified=1
        break
      fi
      [ -n "$fallback" ] || fallback="$picked_wid"
      if [ -z "$want_title" ]; then
        wid="$fallback"
        break
      fi
      # Give a late-loading page a moment to publish its final title before
      # accepting the largest window as an unverified fallback.
      if [ "$i" -ge 8 ]; then
        wid="$fallback"
        break
      fi
      ;;
  esac
  i=$((i + 1))
  sleep 0.15
done
if [ -z "$wid" ]; then
  wid="$fallback"
  title_verified=0
fi
if [ -z "$wid" ]; then
  echo "artex-browser-window-shot: no visible Chromium window for pid ${mcp_pid:-<none>} (DISPLAY=${DISPLAY:-unset})" >&2
  exit 3
fi

# Raise the window so nothing overlaps it during the capture.
xdotool windowactivate "$wid" 2>/dev/null || true

size="${ARTEX_SHOT_WINDOW_SIZE:-}"
if [ -n "$size" ]; then
  _w="${size%x*}"
  _h="${size#*x}"
  if [ -n "$_w" ] && [ -n "$_h" ]; then
    case "$_w" in ''|*[!0-9]*) _w="" ;; esac
    case "$_h" in ''|*[!0-9]*) _h="" ;; esac
    if [ -n "$_w" ] && [ -n "$_h" ]; then
      _cur="$(window_dims "$wid" || true)"
      if [ "$_cur" != "$_w $_h" ]; then
        xdotool windowsize "$wid" "$_w" "$_h" 2>/dev/null || true
        sleep 0.2
      fi
    fi
  fi
fi

# Chromium's JSON viewer renders its toolbar at the top-left of the page and
# keeps the Pretty-print checkbox in a closed shadow root: scripted DOM clicks
# cannot reach it, but a real pointer click works. The browser chrome above the
# page is a constant ~87px tall in this image, so the box sits at ~(105,95)
# regardless of the page width. Only the caller decides when this is a compact
# JSON document; XML/HTML pages never get here.
if [ "${ARTEX_SHOT_PRETTY_JSON:-}" = "1" ]; then
  _jx="${ARTEX_SHOT_PRETTY_JSON_X:-105}"
  _jy="${ARTEX_SHOT_PRETTY_JSON_Y:-95}"
  case "$_jx" in ''|*[!0-9]*) _jx=105 ;; esac
  case "$_jy" in ''|*[!0-9]*) _jy=95 ;; esac
  if xdotool mousemove --window "$wid" "$_jx" "$_jy" 2>/dev/null; then
    if xdotool click 1 2>/dev/null; then
      sleep 0.45
      # Park the pointer below the toolbar so no hover highlight lands in the
      # screenshot, and outside the checkbox so state stays untouched.
      xdotool mousemove --window "$wid" "$_jx" "$((_jy + 45))" 2>/dev/null || true
    fi
  fi
fi

# Capture two frames a moment apart and require them to agree. This rejects
# half-rendered pages and window-switch races; a small tolerance keeps caret
# blink and sub-pixel antialiasing from triggering endless retries.
ref="${ARTEX_SHOT_REFERENCE:-}"
shot_dir="$(dirname "$out")"
shot_base="$(basename "$out")"
f1="$shot_dir/.$shot_base.f1.$$"
f2="$shot_dir/.$shot_base.f2.$$"
cleanup() { rm -f -- "$f1" "$f2"; }
trap cleanup EXIT INT TERM

capture_once() {
  import -window "$wid" "png:$1" 2>/dev/null && [ -s "$1" ]
}

frame_dims() {
  identify -format '%w %h' "$1" 2>/dev/null || true
}

valid_dims() {
  _dims="$(frame_dims "$1")"
  [ -n "$_dims" ] || return 1
  _w="$(printf '%s' "$_dims" | awk '{ print $1 }')"
  _h="$(printf '%s' "$_dims" | awk '{ print $2 }')"
  case "$_w" in ''|*[!0-9]*) return 1 ;; esac
  case "$_h" in ''|*[!0-9]*) return 1 ;; esac
  [ "$_w" -ge 300 ] && [ "$_h" -ge 200 ]
}

stable=0
attempt=0
while [ "$attempt" -lt 6 ]; do
  if capture_once "$f1" && { sleep 0.12; capture_once "$f2"; } && valid_dims "$f2"; then
    _dims="$(frame_dims "$f2")"
    _w="$(printf '%s' "$_dims" | awk '{ print $1 }')"
    _h="$(printf '%s' "$_dims" | awk '{ print $2 }')"
    diff_px="$(compare -metric AE "$f1" "$f2" null: 2>&1 || true)"
    case "$diff_px" in
      ''|*[!0-9]*) diff_px=999999999 ;;
    esac
    limit=$((_w * _h / 500))
    if [ "$diff_px" -le "$limit" ]; then
      stable=1
      break
    fi
  fi
  attempt=$((attempt + 1))
done

if [ "$stable" -ne 1 ]; then
  # Pages with a spinner or other endless animation never settle; keep a real
  # frame rather than losing the address-bar capture, and report stable=0.
  capture_once "$f2" && valid_dims "$f2" || {
    echo "artex-browser-window-shot: capture failed for window $wid" >&2
    exit 7
  }
fi

if [ -n "$ref" ] && [ -s "$ref" ]; then
  ref_sd="$(identify -format '%[fx:standard_deviation]' "$ref" 2>/dev/null || echo 0)"
  cap_sd="$(identify -format '%[fx:standard_deviation]' "$f2" 2>/dev/null || echo 0)"
  if awk -v r="$ref_sd" -v c="$cap_sd" 'BEGIN { exit !(r > 0.02 && c < 0.004) }'; then
    echo "artex-browser-window-shot: capture looks blank while the page has content (ref_sd=$ref_sd cap_sd=$cap_sd)" >&2
    exit 12
  fi
fi

mv -f -- "$f2" "$out"

if [ -n "$want_title" ]; then
  if [ "$title_verified" -eq 1 ]; then
    title_state="verified"
  else
    title_state="unverified"
  fi
else
  title_state="skipped"
fi
echo "captured window=$wid title=$title_state stable=$stable -> $out"
