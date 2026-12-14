#!/usr/bin/env bash
# f10 · load-project - the repo's facts and overlays, in one deterministic call.
#
# The project load (docs/concepts.md). It finds .f10/instructions/, a linked worktree's layered
# on main's, and lists each layer's files. It prints each layer's project.md and the named steps'
# overlays in precedence order, then the inference probes (remote host, stack) and the verify
# commands the binary resolved. It never fails, because absence is a result.
#
# It concatenates and probes, never interprets. The one exception is the worktree layer's `Layering`
# declaration, which decides what gets concatenated. The steps' own text is not printed, because the
# edition build inlines it in each skill and subagent brief.
#
# Usage:  f10-load-project.sh <step> [<step> ...]   project.md, the named steps' overlays, the facts
#         f10-load-project.sh                       facts, layering, listing and probes, no overlays
#         f10-load-project.sh --overlays <step>...  only each layer's overlays for the steps, for a
#                                                   step reading another checkout's (standup, per project)
#   e.g.  f10-load-project.sh review review-local
#
# A flag is never a step name: one from a stale caller is noted and dropped.

set -uo pipefail
cwd="$(pwd)"

# A string, not an array: bash 3.2 trips over "${empty[*]}" under `set -u`.
steps=""
ignored=""
overlays_only=""
for a in "$@"; do
  case "$a" in
    --overlays) overlays_only=1 ;;
    -*) ignored="${ignored:+$ignored }$a" ;;
    *) steps="${steps:+$steps }$a" ;;
  esac
done

# physical form of a path: `pwd` is logical, git's output is already resolved, and the two are
# compared below
canon() { if [ -d "$1" ]; then (cd "$1" && pwd -P); else printf '%s\n' "$1"; fi; }

# hostname of a git remote url (scp-like, ssh://, https://, userinfo, port). Matching the whole
# url would send a gitlab remote whose path contains "github.com" to gh.
host_of() {
  local h="$1"
  h="${h#*://}"
  h="${h#*@}"
  h="${h%%/*}"
  printf '%s\n' "${h%%:*}"
}

# Can f10 reach this host: is gh or glab logged in to it? Covers GitHub Enterprise and self-hosted GitLab with no
# hostname allowlist. Both files hold OAuth tokens: match and return a status, never cat them.
knows_host() {
  [ -f "$1" ] || return 1
  local esc="${2//./\\.}"
  grep -qE "^[[:space:]]*${esc}:" "$1"
}

# spell_digits <name> - each run of digits as the initials of its English words, one segment each.
# A two-digit run from 10 reads as a number (44 -> -f-f-). Any other run reads digit by digit
# (07 -> -z-s-). Must match facts.spellDigits in cli/.
spell_digits() {
  local name="$1" out="" run c i k
  local digits=zottffssen teens=tettffssen tens="  ttffssen"
  i=0
  while [ "$i" -lt "${#name}" ]; do
    c="${name:i:1}"
    case "$c" in
      [0-9])
        run=""
        while [ "$i" -lt "${#name}" ] && [[ "${name:i:1}" == [0-9] ]]; do
          run="$run${name:i:1}"
          i=$((i + 1))
        done
        if [ "${#run}" = 2 ] && [ "${run:0:1}" = 1 ]; then
          out="$out-${teens:${run:1:1}:1}"
        elif [ "${#run}" = 2 ] && [ "${run:0:1}" != 0 ]; then
          out="$out-${tens:${run:0:1}:1}"
          [ "${run:1:1}" = 0 ] || out="$out-${digits:${run:1:1}:1}"
        else
          for ((k = 0; k < ${#run}; k++)); do
            out="$out-${digits:${run:k:1}:1}"
          done
        fi
        out="$out-"
        ;;
      *)
        out="$out$c"
        i=$((i + 1))
        ;;
    esac
  done
  printf '%s' "$out"
}

# project_prefix <name> - the task id prefix for a project with no declared id format: a short
# name with a digit as is (r3 -> R3), initials across segments (git-undo -> GU), else the first
# three characters (herdr -> HER). A prefix with two digits would run into the task number, so the
# name is derived again with its digits spelled (p44 -> PFF). One letter or a leading digit prints
# nothing. Must match facts.ProjectPrefix in cli/, and a parity test there holds both to the same
# names.
project_prefix() {
  local lower seg n=0 first="" initials="" out=""
  lower="$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | tr -- '-_.' '   ')"
  for seg in $lower; do
    seg="$(printf '%s' "$seg" | tr -cd 'a-z0-9')"
    [ -n "$seg" ] || continue
    n=$((n + 1))
    [ "$n" = 1 ] && first="$seg"
    initials="$initials${seg:0:1}"
  done
  if [ "$n" = 1 ]; then
    case "$first" in
      *[0-9]*) if [ "${#first}" -le 4 ]; then out="$first"; else out="${first:0:3}"; fi ;;
      *) out="${first:0:3}" ;;
    esac
  elif [ "$n" -gt 1 ]; then
    out="$initials"
  fi
  out="$(printf '%s' "$out" | tr '[:lower:]' '[:upper:]')"
  if [[ "$out" == [A-Z]* ]] && [ "$(printf '%s' "$out" | tr -cd '0-9' | wc -c)" -ge 2 ]; then
    project_prefix "$(spell_digits "$1")"
    return
  fi
  grep -qE '^[A-Z][A-Z0-9]{1,9}$' <<<"$out" && printf '%s\n' "$out"
}

# operation_line - one fact line when a merge or rebase is in progress, so the catchup step reads
# the tree's state before any of its rules. The other side is named only by a ref
# pointing exactly at it (name-rev's `main~3` would misname the base). `git am` shares
# rebase-apply/ but leaves no `rebasing` mark, so it is not a rebase.
operation_line() {
  local gitdir op sha name short n files
  gitdir="$(git rev-parse --absolute-git-dir 2>/dev/null)" || return 0
  if [ -f "$gitdir/MERGE_HEAD" ]; then
    op="merge with"
    sha="$(git rev-parse -q --verify MERGE_HEAD 2>/dev/null)"
  elif [ -f "$gitdir/rebase-merge/onto" ]; then
    op="rebase onto"
    sha="$(cat "$gitdir/rebase-merge/onto")"
  elif [ -f "$gitdir/rebase-apply/rebasing" ] && [ -f "$gitdir/rebase-apply/onto" ]; then
    op="rebase onto"
    sha="$(cat "$gitdir/rebase-apply/onto")"
  else
    return 0
  fi
  [ -n "$sha" ] || return 0
  short="$(git rev-parse --short "$sha" 2>/dev/null || printf '%s' "${sha:0:7}")"
  # a symref (origin/HEAD) sorts before the branch it points at and shortens to the bare remote
  name="$(git for-each-ref --points-at "$sha" --format='%(if)%(symref)%(then)%(else)%(refname:short)%(end)' refs/heads refs/remotes 2>/dev/null | grep -m1 .)"
  if [ -n "$name" ]; then name="$name ($short)"; else name="$short"; fi
  n="$(git diff --name-only --diff-filter=U 2>/dev/null | grep -c .)"
  files="files"
  [ "$n" = 1 ] && files="file"
  echo "in progress: $op $name, $n unmerged $files"
}

# --- locate the instructions layer(s): main's, a linked worktree's, or both ---
# Anchored to `here`, the checkout root, so a run from a subdirectory sees what one from the top
# does. Both in-tree layers load (main's, then the worktree's) unless the worktree replaces main.
# Out-of-tree is a single layer and a last resort.
src="none"
here="$(git rev-parse --show-toplevel 2>/dev/null)"
here="$(canon "${here:-$(pwd -P)}")"
main="$(git worktree list --porcelain 2>/dev/null | awk '/^worktree /{print $2; exit}')"
if [ -n "${main:-}" ]; then main="$(canon "$main")"; fi
proj="$(basename "${main:-$here}")"
# the user's own f10 dir: F10_USER_DIR when set, as the binary reads it, else ~/.f10
user_dir="${F10_USER_DIR:-$HOME/.f10}"
user_dir_shown="$user_dir"
# shellcheck disable=SC2088 # shown to the reader, never expanded
[ -z "${F10_USER_DIR:-}" ] && user_dir_shown="~/.f10"
# in-repo storage is main's .f10 for every checkout, so removing a worktree loses nothing
storage="${main:-$here}/.f10"

# the base layer is main's, or simply this checkout's where git cannot name a main worktree
base_label="main"
base_root="${main:-$here}"
[ -n "${main:-}" ] || base_label="checkout"

base_instr=""
wt_instr=""
[ -d "$base_root/.f10/instructions" ] && base_instr="$base_root/.f10/instructions"
[ "$here" != "$base_root" ] && [ -d "$here/.f10/instructions" ] && wt_instr="$here/.f10/instructions"

# frontmatter_key <file> <key>: a top-level key's value from the leading `---` block, or nothing.
# Matches layout.layeringDecl; plain awk, so the loader needs neither the binary nor yq.
frontmatter_key() {
  awk -v key="$2" 'NR == 1 && $0 !~ /^---[[:space:]]*$/ { exit }
    NR > 1 && /^---[[:space:]]*$/ { exit }
    NR > 1 && index($0, key ":") == 1 { sub("^" key ":[[:space:]]*", ""); print; exit }' "$1" 2>/dev/null
}

# `layering: replaces` in the worktree's frontmatter drops main's layer; anything else extends
# it. Always extending would leak main's stack into a worktree that rewrote it.
layering="extends"
if [ -n "$wt_instr" ] && [ -n "$base_instr" ]; then
  decl="$(frontmatter_key "$wt_instr/project.md" layering)"
  case "$decl" in *replaces*) layering="replaces" ;; esac
fi

l1_label=""
l1_dir=""
l2_label=""
l2_dir=""
if [ -n "$base_instr" ] && [ -n "$wt_instr" ] && [ "$layering" = "extends" ]; then
  l1_label="$base_label"
  l1_dir="$base_instr"
  l2_label="worktree"
  l2_dir="$wt_instr"
  src="layered - $base_label ($base_root) + worktree ($here)"
elif [ -n "$wt_instr" ]; then
  l1_label="worktree"
  l1_dir="$wt_instr"
  src="worktree ($here)"
  [ -n "$base_instr" ] && src="$src - replaces main"
elif [ -n "$base_instr" ]; then
  l1_label="$base_label"
  l1_dir="$base_instr"
  src="$base_label ($base_root)"
  [ "$here" != "$base_root" ] && src="$src via worktree fallback"
elif [ -d "$user_dir/$proj/instructions" ]; then
  l1_label="out-of-tree"
  l1_dir="$user_dir/$proj/instructions"
  src="out-of-tree ($user_dir_shown/$proj)"
  storage="$user_dir/$proj"
fi

# What a team's edition bakes in: a project.md inside the plugin this script ships in, read under
# every project layer. Its overlays are not here, because the build wrote them into the steps.
# The marker says whether the build baked one, as layout.Locate reads it.
# The edition is the one the repo names in its `edition:` key, the worktree's layer before main's.
# A repo that names none, or names this plugin's, takes this plugin's. Another edition's plugin is
# found through the root that edition recorded, as the binary finds it.
ed_dir=""
plugin_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." 2>/dev/null && pwd -P)"
own_edition="$(awk '/^name:/ { print $2; exit }' "$plugin_root/.edition" 2>/dev/null)"
claimed=""
for d in "$l2_dir" "$l1_dir"; do
  [ -n "$d" ] && [ -z "$claimed" ] && claimed="$(frontmatter_key "$d/project.md" edition | sed -e 's/[[:space:]]#.*$//' | tr -d "\"'[:space:]")"
done
if [ -n "$claimed" ] && [ "$claimed" != "$own_edition" ]; then
  # only a name the binary takes as an edition (edition.Parse): the key is a repo's text, and it
  # becomes part of a path here
  if [[ "$claimed" =~ ^[a-z][a-z0-9-]{0,31}$ ]]; then
    plugin_root="$(head -n1 "$HOME/.claude/$claimed/plugin-root" 2>/dev/null)"
  else
    plugin_root=""
  fi
fi
if [ -n "$plugin_root" ] && [ -f "$plugin_root/instructions/project.md" ] &&
  grep -qE '^baked:[[:space:]]*true' "$plugin_root/.edition" 2>/dev/null; then
  ed_dir="$plugin_root/instructions"
fi

print_edition_layer() {
  [ -n "$ed_dir" ] || return 0
  echo "--- layer: edition ($ed_dir) ---"
  echo "--- project.md ---"
  cat "$ed_dir/project.md"
  echo
  echo "note: the edition bakes these facts in for every repo; a layer below that sets one of them to another value is an error, not an override"
  echo
}

# the .md basenames a layer holds, requested or not. Without it an unrequested overlay is
# invisible (layer blocks and `absent:` cover only requested names), and so is any
# project-defined step.
list_md() {
  local out=""
  shopt -s nullglob
  for f in "$1"/*.md; do out="${out:+$out, }${f##*/}"; done
  shopt -u nullglob
  printf '%s\n' "${out:-none}"
}

# print one layer: its project.md, then the requested steps' overlays
print_layer() {
  echo "--- layer: $1 ($2) ---"
  if [ -f "$2/project.md" ]; then
    echo "--- project.md ---"
    cat "$2/project.md"
    echo
    if [ "$(head -n1 "$2/project.md" | tr -d '[:space:]')" != "---" ]; then
      echo "note: this project.md has no frontmatter, so the binary reads none of its facts and takes every default"
    fi
  fi
  for s in $steps; do
    if [ -f "$2/$s.md" ]; then
      echo "--- overlay: $s.md ---"
      cat "$2/$s.md"
      echo
    fi
  done
}

supplied() { # supplied <file.md>
  { [ -n "$l1_dir" ] && [ -f "$l1_dir/$1" ]; } && return 0
  { [ -n "$l2_dir" ] && [ -f "$l2_dir/$1" ]; } && return 0
  return 1
}

# --overlays: the overlays alone, layered as below, with no step, project.md or probe
if [ -n "$overlays_only" ]; then
  echo "=== f10 overlays @ $here ($src) ==="
  print_overlays() { # print_overlays <layer dir>
    [ -n "$1" ] || return 0
    for s in $steps; do
      if [ -f "$1/$s.md" ]; then
        echo "--- overlay: $s.md ($1) ---"
        cat "$1/$s.md"
        echo
      fi
    done
  }
  print_overlays "$l1_dir"
  print_overlays "$l2_dir"
  absent=""
  for s in $steps; do
    supplied "$s.md" || absent="${absent:+$absent, }$s.md"
  done
  echo "absent: ${absent:-none}"
  echo "=== end f10 overlays ==="
  exit 0
fi

echo "=== f10 project @ $cwd ==="
echo "checkout root: $here"
echo "steps requested: ${steps:-none - facts only, no overlays}"
[ -n "$ignored" ] && echo "note: ignoring unknown flag(s): $ignored - name the steps instead"
echo "instructions source: $src"
if [ -n "$l1_dir" ]; then
  files="$l1_label: $(list_md "$l1_dir")"
  [ -n "$l2_dir" ] && files="$files | $l2_label: $(list_md "$l2_dir")"
  echo "instructions files: $files"
fi
echo "storage root: $storage  (plans -> $storage/plans/)"
operation_line
# a config below the root is not a per-directory config - say so rather than pass it over silently
if [ "$(canon "$cwd")" != "$here" ] && [ -d "$cwd/.f10/instructions" ]; then
  echo "note: ignoring nested $cwd/.f10/instructions - loading is anchored to the checkout root"
fi
echo

# --- the instructions, in precedence order: later in this output wins ---
if [ -z "$l1_dir" ]; then
  print_edition_layer
  echo "--- instructions ---"
  echo "ABSENT - no .f10/instructions/ found. Infer from the signals below; suggest \`f10 init\`,"
  echo "which writes $here/.f10/instructions/project.md from these same probes."
  echo
else
  if [ -n "$l2_dir" ]; then
    echo "layering: $l1_label -> worktree, later wins ($l1_label/project.md ->"
    echo "  $l1_label/<step>.md -> worktree/project.md -> worktree/<step>.md)"
  else
    echo "layering: single layer - $l1_label/project.md -> $l1_label/<step>.md, later wins"
  fi
  [ -n "$ed_dir" ] && echo "  under them all: the edition's baked project.md, which no layer overrides"
  echo
  print_edition_layer
  print_layer "$l1_label" "$l1_dir"
  [ -n "$l2_dir" ] && print_layer "$l2_label" "$l2_dir"
  absent=""
  supplied project.md || absent="project.md"
  for s in $steps; do
    supplied "$s.md" || absent="${absent:+$absent, }overlay: $s.md"
  done
  echo "absent: ${absent:-none}"
  echo
fi

# --- the agent profile each requested step runs on: the binary resolves the user's file, the
# project's map and the flows (facts, never this script); a step that spawns a subagent passes
# its line's Agent tool form, and every other step reads that it runs inline ---
if [ -n "$steps" ]; then
  echo "--- agent profiles (f10 agents; a step with a kind-scoped key prints a line per kind) ---"
  if command -v f10 >/dev/null 2>&1; then
    # shellcheck disable=SC2086 # the steps are separate words on purpose
    f10 agents $steps 2>&1 || echo "note: f10 agents failed (above); every step runs on the kind's default"
  else
    echo "note: f10 is not on PATH; every step runs on the kind's default (claude, no flag passed)"
  fi
  echo
fi

# --- verify, resolved by the binary (declared beats detected, layers merged), so no step re-derives
# it. An older binary ignores the argument and prints its whole config: only a verify: line counts ---
echo "--- verify (run these, keeping project.md's \"never run X\" rules; a judgment or absent line is yours to settle) ---"
vline=""
command -v f10 >/dev/null 2>&1 && vline="$(f10 config verify 2>/dev/null)"
case "$vline" in
  verify:*) printf '%s\n' "$vline" ;;
  *)
    echo "note: f10 config verify gave no verify line; settle verify from project.md and these probes"
    { [ -f justfile ] || [ -f Justfile ]; } && echo "note: justfile present: read its recipes for lint and test"
    [ -f Makefile ] && echo "note: Makefile present: read its targets for lint and test"
    ;;
esac
echo

echo "--- inferred signals (deterministic; use only where project.md is silent) ---"
origin="$(git remote get-url origin 2>/dev/null || true)"
if [ -n "${origin:-}" ]; then
  echo "remote: $origin"
  rhost="$(host_of "$origin")"
  gh_hosts="${GH_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/gh}/hosts.yml"
  glab_cfg="${GLAB_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/glab-cli}/config.yml"
  # the host only: naming a CLI would steer agents past the f10 pr and task commands
  if [ -z "$rhost" ]; then
    echo "host: none (local path remote)"
  elif [ "$rhost" = github.com ] || [ "$rhost" = gitlab.com ] ||
    knows_host "$gh_hosts" "$rhost" || knows_host "$glab_cfg" "$rhost"; then
    echo "host: $rhost"
  else
    echo "host: $rhost  (no gh or glab login covers it, so f10's pr and task commands cannot reach it) - confirm with user"
  fi
else
  echo "remote: none (no origin)"
fi
# the prefix names plan files and finds a branch's task, so once used it should be declared
# (f10 init writes it) rather than move with a rename
prefix="$(project_prefix "$proj")"
if [ -n "$prefix" ]; then
  echo "task id prefix: $prefix  (derived from the project name \"$proj\"; applies where project.md declares no id format; \`f10 init\` freezes it)"
fi
for f in go.mod Gemfile package.json; do
  [ -f "$f" ] && echo "stack signal: $f present"
done
ls ./*.gemspec >/dev/null 2>&1 && echo "stack signal: *.gemspec present"
if [ -d "$storage/plans" ]; then
  shopt -s nullglob
  plans=("$storage"/plans/*.md)
  shopt -u nullglob
  echo "existing plans: ${#plans[@]} file(s) in $storage/plans/"
fi
echo
echo "=== end f10 project (nothing was fetched, written, or created) ==="
