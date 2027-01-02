#!/usr/bin/env bash
# f10 · state - the status-line segment, and a check that it is wired up.
#
# Steps write a phase of the capture, plan, ship chain as they enter and leave it, through the
# binary's `state` verbs, which own the file. The daemon, stall detection, `f10 stats`, `f10 status`
# and the ledger read it. The status line draws an f10 marker for the session's project, what
# waits on the user or the daemon, and the step its own run is at.
#
# This script only reads, because the status line runs it on every refresh and a `while read` loop
# costs no process start. The renderer is cosmetic: a missing file exits 0 silently. An unknown
# verb prints the usage and exits 2.
#
# Usage:
#   f10-state.sh render [<session id>]  the status-line segment: the f10 marker, the open asks, the batch notices, the step the session's run is at, what the daemon does with this checkout's task and a pending daemon refresh, from the status-line JSON on stdin
#   f10-state.sh doctor                 is any of this actually wired up?
#
# A fixed path, not ${CLAUDE_PLUGIN_DATA}: the renderer runs from the user's `statusLine` command,
# which never sees that variable, so writers and reader would disagree on the file.
#
# Keyed by session, not repo: two sessions over one checkout are two runs, and `/clear` mints a new
# id that retires the badge. Kept outside the repo for stealth mode (docs/concepts.md).
#
# The statusline symlink points here. `f10 hook` re-points it at every session start.

set -uo pipefail

# The edition is the plugin manifest's name, and it names the per-user dirs. Run through the
# statusline link, ~/.claude/<edition>/statusline, the link's dir names it with no process spawned,
# since this runs on every status-line tick. Otherwise it is read from the manifest of the plugin
# this script belongs to. With neither, the edition is f10.
ed=""
src="${BASH_SOURCE[0]}"
if [ -L "$src" ] && [ "${src##*/}" = statusline ] &&
  [ "${src%/*/statusline}" = "${src%/.claude/*/statusline}/.claude" ]; then
  ed="${src%/statusline}"
  ed="${ed##*/}"
else
  [ -L "$src" ] && src="$(readlink "$src")"
  ed="$(sed -n 's/^[^"]*"name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
    "$(dirname "$src")/../.claude-plugin/plugin.json" 2>/dev/null | head -n 1)"
fi
ed="${ed:-f10}"
state_dir="${F10_STATE_DIR:-$HOME/.claude/$ed/state}"
inbox_dir="${F10_INBOX_DIR:-$HOME/.claude/$ed/inbox}" # one file per open ask, any project

sid=""
file=""

# session id: the status line's ($1), then the F10_SESSION_ID override, then the one Claude Code
# exports into every Bash call. Empty is normal for a run by hand from a plain shell.
find_sid() {
  sid="${1:-${F10_SESSION_ID:-${CLAUDE_CODE_SESSION_ID:-}}}"
  [ -n "$sid" ] || return 1
  sid="${sid//[^A-Za-z0-9._-]/_}" # it names a file; a session id never needs anything else
  file="$state_dir/$sid.state"
}

# `f10 lore add` names the agent's model from `<session>.model`. SessionStart records the model a
# session started on; the status line sees every `/model` switch, and rewriting when the run's
# state file is newer keeps a live session's file from being pruned.
remember_model() {
  local id="$1" mf cur=""
  [ -n "$id" ] && [ -n "$sid" ] || return 0
  mf="$state_dir/$sid.model"
  [ -f "$mf" ] && read -r cur <"$mf"
  if [ "$cur" != "$id" ] || [ "$mf" -ot "$file" ]; then
    { printf '%s\n' "$id" >"$mf"; } 2>/dev/null
  fi
  return 0
}

# This project's open asks as ` 󰚇 FT-12 +2`, or nothing. It globs and never parses, because
# it runs on every refresh. An ask's file name starts with its project's hash, which the
# SessionStart hook writes to `<session>.project`. With no such file, every project's asks show.
# Shown with or without a run. The icon is md-inbox (U+F0687, Nerd Fonts).
asks_segment() {
  _asks=""
  local n=0 f first="" hash="" glob="*"
  if [ -n "$sid" ] && [ -f "$state_dir/$sid.project" ]; then
    read -r hash <"$state_dir/$sid.project"
    case "$hash" in '' | *[!0-9a-f]*) hash="" ;; esac # a hand-edited file must not widen the glob
    [ -n "$hash" ] && glob="$hash-*"
  fi
  # the first in name order: finding the oldest would stat every file on each refresh
  for f in "$inbox_dir"/$glob.yaml; do
    [ -e "$f" ] || continue
    n=$((n + 1))
    [ -n "$first" ] || first="$f"
  done
  [ "$n" -gt 0 ] || return 0

  # <project-hash>-<TASK>.yaml: the hash is hex, so its first dash ends it
  local id="${first##*/}"
  id="${id%.yaml}"
  id="${id#*-}"
  local more=""
  [ "$n" -gt 1 ] && more="+$((n - 1))"

  # OSC 8 links: Ctrl+click opens the ask's file, and +N the inbox directory
  if [ "${F10_STATE_LINK:-1}" != "0" ]; then
    id=$'\033]8;;file://'"$first"$'\033\\'"$id"$'\033]8;;\033\\'
    [ -n "$more" ] && more=$'\033]8;;file://'"$inbox_dir/"$'\033\\'"$more"$'\033]8;;\033\\'
  fi

  local text="󰚇 $id${more:+ $more}"
  _asks=" $text"
  if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
    _asks=" "$'\033[1;33m'"$text"$'\033[0m'
  fi
}

# This project's batch notices as ` ✗ FT-12 stopped ✓ 3 tasks done, 2 tasks planned`, or nothing.
# Halts show first, because they need the user. The daemon's files, `asks.NoticeEnd`, are named
# `<project hash>.<batch>.<halt|done>[.<task>]`. Their one line is the task ids joined with +, then
# a word. An older daemon named one task and counted the rest as a trailing `+N`.
notices_segment() {
  _notices=""
  local hash="" glob="*" f base line name word id key i more seen=""
  if [ -n "$sid" ] && [ -f "$state_dir/$sid.project" ]; then
    read -r hash <"$state_dir/$sid.project"
    case "$hash" in '' | *[!0-9a-f]*) hash="" ;; esac # a hand-edited file must not widen the glob
    [ -n "$hash" ] && glob="$hash"
  fi

  # per outcome: how many tasks, and the last one named. macOS's bash 3.2 has no associative arrays
  local words=(stopped 'done' planned cancelled closed) count=(0 0 0 0 0) one=("" "" "" "" "")
  # $glob is a pattern or a checked hex hash
  # shellcheck disable=SC2231
  for f in "$inbox_dir/notices"/$glob.*.halt "$inbox_dir/notices"/$glob.*.halt.* "$inbox_dir/notices"/$glob.*.done \
    "$inbox_dir/notices"/$glob.*.done.*; do
    [ -e "$f" ] || continue
    line=""
    { read -r line <"$f"; } 2>/dev/null
    line="${line//[^A-Za-z0-9 ._+#:-]/}" # nothing a terminal would act on

    more=0
    case "${line##* }" in
      +[1-9] | +[1-9][0-9] | +[1-9][0-9][0-9]) more="${line##*+}" line="${line% *}" ;;
      +*) line="${line% *}" ;; # a hand-edited count must not reach the arithmetic
    esac
    word="${line##* }"
    name="${line% *}"

    base="${f##*/}"
    i=1
    case "$base" in
      *.halt | *.halt.*) i=0 ;;
      *) case "$word" in planned) i=2 ;; stopped) i=3 ;; closed) i=4 ;; esac ;; # a batch the user stopped is no halt
    esac

    count[i]=$((count[i] + more))
    if [ -z "$name" ]; then
      count[i]=$((count[i] + 1))
      continue
    fi
    # a named task counts once however many batches name it
    name="$name+"
    while [ -n "$name" ]; do
      id="${name%%+*}"
      name="${name#*+}"
      key="|${base%%.*} $i $id|"
      case "$seen" in *"$key"*) continue ;; esac
      [ -n "$id" ] || continue
      seen="$seen$key"
      count[i]=$((count[i] + 1))
      one[i]="$id"
    done
  done

  local halts="" ends="" text
  for i in 0 1 2 3 4; do
    [ "${count[i]}" -gt 0 ] || continue
    text="${count[i]} tasks"
    [ "${count[i]}" -gt 1 ] || text="${one[i]:-1 task}"
    text="$text ${words[i]}"
    if [ "$i" = 0 ]; then halts="✗ $text"; else ends="${ends:+$ends, }$text"; fi
  done
  [ -n "$ends" ] && ends="✓ $ends"

  if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
    [ -n "$halts" ] && halts=$'\033[1;31m'"$halts"$'\033[0m'
    [ -n "$ends" ] && ends=$'\033[32m'"$ends"$'\033[0m'
  fi
  _notices="${halts:+ $halts}${ends:+ $ends}"
}

# This project's PRs whose head holds commits newer than their title and body, as ` 󰜘 FT-12 +1`,
# or nothing. The watcher rewrites `<project-hash>.behind` each pass, one task id a line, and the
# session start prunes a list a stopped watcher left, so this only reads. With no project recorded,
# every project's show. The icon is md-source_commit (U+F0718, Nerd Fonts).
behind_segment() {
  _behind=""
  local n=0 f id first="" hash="" glob="*"
  if [ -n "$sid" ] && [ -f "$state_dir/$sid.project" ]; then
    read -r hash <"$state_dir/$sid.project"
    case "$hash" in '' | *[!0-9a-f]*) hash="" ;; esac # a hand-edited file must not widen the glob
    [ -n "$hash" ] && glob="$hash"
  fi
  for f in "$state_dir"/$glob.behind; do
    [ -f "$f" ] || continue
    while read -r id || [ -n "$id" ]; do
      case "$id" in '' | *[!0-9A-Za-z#!_.-]*) continue ;; esac # a hand-edited file prints nothing odd
      n=$((n + 1))
      [ -n "$first" ] || first="$id"
    done <"$f"
  done
  [ "$n" -gt 0 ] || return 0

  local text="󰜘 $first"
  [ "$n" -gt 1 ] && text="$text +$((n - 1))"
  _behind=" $text"
  if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
    _behind=" "$'\033[33m'"$text"$'\033[0m'
  fi
}

# What the daemon does with the task of this session's own checkout, as ` 󰥔 testing before the push, 2m`,
# or nothing. The pane is idle meanwhile, so it says that the task is not stuck. The daemon writes
# `<pid> <since> <slow at> <text>` to `<checkout hash>.work`, and the session start hook the checkout's
# hash as the second line of `<session>.project`. A daemon that died leaves the file, so its pid is
# asked first. The clock is read only with a file there, as it costs the one process this part starts.
# The icon is md-clock_outline (U+F0954, Nerd Fonts).
work_segment() {
  _work=""
  local _ hash="" pid="" since="" slow="" text="" now age color=2
  [ -n "$sid" ] && [ -f "$state_dir/$sid.project" ] || return 0
  { read -r _ && read -r hash; } <"$state_dir/$sid.project" 2>/dev/null
  case "$hash" in '' | *[!0-9a-f]*) return 0 ;; esac
  [ -f "$state_dir/$hash.work" ] || return 0
  read -r pid since slow text <"$state_dir/$hash.work" 2>/dev/null || return 0
  case "$pid$since$slow" in '' | *[!0-9]*) return 0 ;; esac # a hand-edited file prints nothing odd
  text="${text//[[:cntrl:]]/}"                              # nothing a terminal would act on
  [ -n "$text" ] && [ -n "$slow" ] && kill -0 "$pid" 2>/dev/null || return 0

  if [ "$since" -gt 0 ]; then
    now="$(date +%s)"
    age=$((now - since))
    [ "$age" -ge 0 ] || age=0
    if [ "$age" -lt 60 ]; then
      text="$text, ${age}s"
    elif [ "$age" -lt 3600 ]; then
      text="$text, $((age / 60))m"
    elif [ "$age" -lt 86400 ]; then
      text="$text, $((age / 3600))h"
    else
      text="$text, $((age / 86400))d"
    fi
    if [ "$slow" -gt 0 ] && [ "$now" -ge "$slow" ]; then
      text="$text, slow" color=33
    fi
  fi

  _work=" 󰥔 $text"
  if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
    _work=" "$'\033['"${color}m󰥔 $text"$'\033[0m'
  fi
}

# Where the session's own run is, as ` building (3 of 9)`, or nothing. The binary writes `<unix time> <text>`
# to `<session>.step` with the run's state, and removes it once no phase runs. A line older than the run's
# time to live is a dead run's. The clock is read only with a file there.
step_segment() {
  _step=""
  local at="" text="" ttl="${F10_STATE_TTL:-86400}"
  [ -n "$sid" ] && [ -f "$state_dir/$sid.step" ] || return 0
  read -r at text <"$state_dir/$sid.step" 2>/dev/null || return 0
  case "$at" in '' | *[!0-9]*) return 0 ;; esac # a hand-edited file prints nothing odd
  case "$ttl" in '' | *[!0-9]*) ttl=86400 ;; esac
  text="${text//[[:cntrl:]]/}" # nothing a terminal would act on
  [ -n "$text" ] && [ $(($(date +%s) - at)) -le "$ttl" ] || return 0

  _step=" $text"
  if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
    _step=" "$'\033[2m'"$text"$'\033[0m'
  fi
}

# A pending daemon refresh as ` 󰚰 0.82.0 after 2`, or nothing: the daemon writes
# `<version> <batches>` to the run dir's `refresh` while a newer f10 waits for its batches to
# end. The run dir resolves as `daemon.RunDir` does. The icon is md-update (U+F06B0, Nerd Fonts).
refresh_segment() {
  _refresh=""
  local run="${F10_RUN_DIR:-}" ver="" n=""
  if [ -z "$run" ]; then
    if [ -n "${XDG_RUNTIME_DIR:-}" ]; then
      run="$XDG_RUNTIME_DIR/f10"
    else
      run="${F10_USER_DIR:-$HOME/.f10}/run"
    fi
  fi
  [ -f "$run/refresh" ] || return 0
  read -r ver n <"$run/refresh" 2>/dev/null || [ -n "$ver" ] || return 0
  case "$ver" in '' | *[!0-9a-z.+-]*) return 0 ;; esac # a hand-edited file prints nothing odd
  case "$n" in '' | *[!0-9]*) n=0 ;; esac

  local text="󰚰 $ver after $n"
  _refresh=" $text"
  if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
    _refresh=" "$'\033[2m'"$text"$'\033[0m'
  fi
}

render() {
  local want="${1:-}"
  # The piped status-line JSON carries the authoritative session id; the environment is the
  # by-hand fallback. Parsed with string operations, to spare a `jq` per refresh.
  local model=""
  if [ -z "$want" ] && [ ! -t 0 ]; then
    local blob rest
    blob="$(cat 2>/dev/null)"
    rest="${blob#*\"session_id\"}"
    if [ "$rest" != "$blob" ]; then
      rest="${rest#*\"}"
      want="${rest%%\"*}"
    fi
    rest="${blob#*\"model\"}"
    if [ "$rest" != "$blob" ]; then
      rest="${rest#*\"id\"}"
      rest="${rest#*\"}"
      model="${rest%%\"*}"
    fi
  fi

  # the session first: it names the project whose asks show
  find_sid "$want"
  asks_segment
  notices_segment
  behind_segment
  work_segment
  # the daemon works while the agent is idle, so its step is the one that is true
  _step=""
  [ -n "$_work" ] || step_segment
  refresh_segment
  remember_model "$model"

  # The F10 keycap (md-keyboard_f10, U+F12B4, Nerd Fonts) says f10 is on for the session's project,
  # which the session start hook records, and marks the asks as f10's. Without a Nerd Font it
  # degrades to one tofu cell.
  # Another edition has no keycap of its own, so it shows its name.
  local label="" mark="󱊴"
  [ "$ed" = f10 ] || mark="$ed"
  if [ -f "$state_dir/$sid.project" ] || [ -n "$_asks" ] || [ -n "$_notices" ] || [ -n "$_behind" ] || [ -n "$_step" ]; then
    label=" $mark"
    if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
      label=" "$'\033[2m'"$mark"$'\033[0m'
    fi
  fi

  # Leading space, so a status-line script can append the result unconditionally.
  printf '%s%s%s%s%s%s%s' "$label" "$_asks" "$_notices" "$_step" "$_work" "$_behind" "$_refresh"
}

cmd_doctor() {
  local sid_src="none"
  [ -n "${CLAUDE_CODE_SESSION_ID:-}" ] && sid_src="CLAUDE_CODE_SESSION_ID"
  [ -n "${F10_SESSION_ID:-}" ] && sid_src="F10_SESSION_ID"
  find_sid
  echo "=== f10 state ==="
  printf 'state dir   %s\n' "$state_dir"
  printf 'session     %s (from %s)\n' "${sid:--}" "$sid_src"
  printf 'state file  %s\n' "${file:--}"
  printf 'notices     %s\n' "$inbox_dir/notices"
  if [ -n "$file" ] && [ -f "$file" ]; then
    printf 'exists      yes\n'
  else
    printf 'exists      no - no f10 run has reported a phase in this session\n'
  fi
  if [ -d "$state_dir" ]; then
    printf 'files       %s\n' "$(find "$state_dir" -type f -name '*.state' 2>/dev/null | wc -l | tr -d ' ')"
  fi
  local link="$HOME/.claude/$ed/statusline"
  if [ -L "$link" ]; then
    printf 'statusline  %s -> %s\n' "$link" "$(readlink "$link")"
  else
    printf 'statusline  %s ABSENT - it is relinked at session start, so start a session\n' "$link"
  fi
  echo
  echo "--- rendered ---"
  local seg
  seg="$(render "" </dev/null)"
  if [ -n "$seg" ]; then
    printf '[%s ]\n' "$seg"
  else
    echo "(nothing - no project record, no open asks and no batch notices for this session)"
  fi
  echo
  echo "--- status line ---"
  echo "In your settings.json statusLine command, after stdin is read into \$input:"
  echo "  f10=\$(printf '%s' \"\$input\" | \"\$HOME/.claude/$ed/statusline\" 2>/dev/null)"
  echo "then append \"\$f10\" to what it prints. See docs/statusline.md in the plugin."
  exit 0
}

# Invoked through the status-line symlink there is no subcommand to give - the name is the verb.
[ "${0##*/}" = "statusline" ] && set -- render "$@"

case "${1:-}" in
  render)
    shift
    render "${1:-}"
    ;;
  doctor) cmd_doctor ;;
  *)
    printf '%s - the run state as the status line draws it; the binary state verbs write it.\n' "${0##*/}" >&2
    cat >&2 <<'USAGE'

  render [<session id>]    the status-line segment, open asks shown; status-line JSON on stdin
  doctor                   is any of this actually wired up?
USAGE
    exit 2
    ;;
esac
