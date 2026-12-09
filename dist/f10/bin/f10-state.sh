#!/usr/bin/env bash
# f10 · state - the status-line segment, and the badge calls step prose types.
#
# Steps write a phase of the capture, plan, ship chain as they enter and leave it; the daemon, stall
# detection, `f10 stats`, `f10 status` and the ledger read it. The status line draws only an f10
# marker for the session's project and the open asks.
#
# The binary owns the file: `f10 state` writes it and `f10 hook` handles every hook event. This
# script keeps two jobs. It renders, because the status line runs it on every refresh and a `while
# read` loop costs no process. And it forwards the writer verbs to the binary under the name step
# prose types.
#
# The renderer is cosmetic: a missing binary or a missing file exits 0 silently. Only a malformed
# call (an unknown phase or status) exits 2: that is a typo in step prose.
#
# Usage:
#   f10-state.sh set <capture|plan|ship> <upcoming|running|done|failed|partial|skipped|prior|blocked> [<leaf>]
#   f10-state.sh task <id> [<url>]      record the task this run is about
#   f10-state.sh note <reason> [<next>] why a run stopped, and what unblocks it
#   f10-state.sh ask <text> [<context>] the question a driven run stopped on, options included, and its background
#   f10-state.sh wait <base-task>       the base a driven ship stopped for, its branch without code yet
#   f10-state.sh stop guard            the stop ship left is its catchup guard's; the daemon catches up, then resumes it
#   f10-state.sh done <step>            a step with no phase (catchup) reported; the daemon reads it as its end
#   f10-state.sh final <step>           declare the ship pipeline's last step
#   f10-state.sh pipeline <step>...     declare the ship pipeline's steps, the last one final
#   f10-state.sh show                   the current run, human-readable (`f10 status` says more)
#   f10-state.sh clear | prune          drop this session's state | drop long-dead sessions
#   f10-state.sh render [<session id>]  the status-line segment: the f10 marker, the open asks and a pending daemon refresh, from the status-line JSON on stdin
#   f10-state.sh doctor                 is any of this actually wired up?
#
# A fixed path, not ${CLAUDE_PLUGIN_DATA}: the renderer runs from the user's `statusLine` command,
# which never sees that variable, so writers and reader would disagree on the file.
#
# Keyed by session, not repo: two sessions over one checkout are two runs, and `/clear` mints a new
# id that retires the badge. Kept outside the repo for stealth mode (conventions/context.md).
#
# The statusline symlink points here; `f10 hook` re-points it at every session start. The
# `<session>.conventions` marker beside the run state is written by `f10 preamble`; doctor reads it.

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
  refresh_segment
  remember_model "$model"

  # The F10 keycap (md-keyboard_f10, U+F12B4, Nerd Fonts) says f10 is on for the session's project,
  # which the session start hook records, and marks the asks as f10's. Without a Nerd Font it
  # degrades to one tofu cell.
  # Another edition has no keycap of its own, so it shows its name.
  local label="" mark="󱊴"
  [ "$ed" = f10 ] || mark="$ed"
  if [ -f "$state_dir/$sid.project" ] || [ -n "$_asks" ]; then
    label=" $mark"
    if [ -z "${NO_COLOR:-}" ] && [ "${F10_STATE_COLOR:-1}" != "0" ]; then
      label=" "$'\033[2m'"$mark"$'\033[0m'
    fi
  fi

  # Leading space, so a status-line script can append the result unconditionally.
  printf '%s%s%s' "$label" "$_asks" "$_refresh"
}

# --- the writer verbs -------------------------------------------------------------------------

# The binary writes; this name stays because step prose types it. Cached only, so a step's badge
# call never waits on a download or build; with no binary yet it is a no-op, like a missing file.
forward() {
  local out rc
  out="$(F10_SHIM_CACHED_ONLY=1 "$(dirname "${BASH_SOURCE[0]}")/f10" state "$@" 2>&1)"
  rc=$?
  if [ "$rc" = 2 ]; then
    printf '%s\n' "$out" >&2
    exit 2
  fi
  [ "$rc" = 0 ] && [ -n "$out" ] && printf '%s\n' "$out"
  exit 0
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
  if [ -n "$file" ] && [ -f "$file" ]; then
    printf 'exists      yes\n'
  else
    printf 'exists      no - no f10 run has reported a phase in this session\n'
  fi
  if [ -n "$sid" ] && [ -f "$state_dir/$sid.conventions" ]; then
    printf 'rules       loaded (f10 preamble)\n'
  else
    printf 'rules       not told yet in this session - the first f10 skill does it\n'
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
    echo "(nothing - no project record and no open asks for this session)"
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
  set | task | note | ask | wait | stop | done | final | pipeline | show | clear | prune) forward "$@" ;;
  render)
    shift
    render "${1:-}"
    ;;
  doctor) cmd_doctor ;;
  *)
    cat >&2 <<'USAGE'
f10-state.sh - where an f10 run is right now, for the status line to render.

  set <capture|plan|ship> <upcoming|running|done|failed|partial|skipped|prior|blocked> [<leaf>]
  task <id> [<url>]        record the task this run is about
  note <reason> [<next>]   why a run stopped, and what unblocks it
  ask <text> [<context>]   the question a driven run stopped on, options included, and its background
  wait <base-task>         the base a driven ship stopped for, its branch without code yet
  stop guard               the stop ship left is its catchup guard's; the daemon catches up, then resumes it
  done <step>              a step with no phase (catchup) reported; the daemon reads it as its end
  final <step>             declare the ship pipeline's last step
  pipeline <step>...       declare the ship pipeline's steps, the last one final
  show                     the current run, human-readable
  clear | prune            drop this session's state | drop long-dead sessions
  render [<session id>]    the status-line segment, open asks shown; status-line JSON on stdin
  doctor                   is any of this actually wired up?
USAGE
    exit 2
    ;;
esac
