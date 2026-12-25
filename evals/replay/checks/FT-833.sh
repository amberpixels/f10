# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-833: a base the tracker closed, or whose PR merged, is finished although its plan is still live.
fixture() { # fixture <live|none> <project.md tracker> <prs json> <issues json>: AB-2's body says After: AB-1
  rm -rf "$SANDBOX/app" "$SANDBOX/origin.git" "$SANDBOX"/app.*
  repo app "$2"
  github_origin
  github "{\"prs\":$3,\"issues\":$4}"
  herdr '[]'
  # the plan is older than the merge, so it is a leftover and not a plan for more work
  [ "$1" = none ] || { echo "# AB-1: Base" >"$REPO/.f10/plans/AB-1.md" && touch -t 202611010000 "$REPO/.f10/plans/AB-1.md"; }
  echo "# AB-2: Next" >"$REPO/.f10/plans/AB-2.md"
}
issues() { # issues <base's state>
  jq -sc add <<<"$(gh_issue 1 'AB-1: Base' "$1" 'Body.')$(gh_issue 2 'AB-2: Next' OPEN $'Body.\n\nAfter: AB-1')"
}
GITHUB=$'tracker:\n  kind: github\n  id: AB-###'
MERGED="[$(gh_pr 9 'AB-1: Base' MERGED AB-1/base 1111111111111111111111111111111111111111 2222222222222222222222222222222222222222)]"

asked() { grep -qE 'herdr (workspace|worktree) (create|open)' "$CALLS"; }
start() { # start: runs until AB-2's workspace opens or the start gives up; sets opened
  : >"$CALLS"
  : >"$OUT"
  opened=no
  (cd "$REPO" && exec timeout 20 "$BIN" start AB-2 --foreground </dev/null >"$OUT" 2>&1) &
  local pid=$!
  while kill -0 "$pid" 2>/dev/null; do
    if asked; then
      sleep 2 # the leftover plan may be archived just after
      kill "$pid" 2>/dev/null
      break
    fi
    sleep 0.2
  done
  wait "$pid" 2>/dev/null
  # asked again here, because a start can open the workspace and end between two looks
  if asked; then opened=yes; fi
}
said() { tr '\n' ' ' <"$OUT" | cut -c1-250; }

fixture live "$GITHUB" '[]' "$(issues CLOSED)"
start
check "a base the tracker closed is finished despite its live plan" "$(said)" test "$opened" = yes
check "the leftover plan is archived, or named with f10 janitor" "$(said)" \
  sh -c "[ $opened = yes ] && { [ ! -e '$REPO/.f10/plans/AB-1.md' ] || grep -q janitor '$OUT'; }"

# A tracker that says "open" beside a merged PR is left out: the task's text can
# be read both ways there, since a task may ship in several PRs. This tracker
# states nothing, so the merged PR alone decides.
fixture live $'tracker:\n  kind: notion\n  id: AB-###' "$MERGED" '{}'
cat >"$REPO/.f10/driver" <<'EOF'
#!/bin/sh
case "$1 $2" in
"read 1") printf '# AB-1: Base\n\nBody.\n' ;;
"read 2") printf '# AB-2: Next\n\nBody.\n\nAfter: AB-1\n' ;;
*) exit 3 ;;
esac
EOF
chmod +x "$REPO/.f10/driver"
start
check "a base whose PR merged is finished despite its live plan" "$(said)" test "$opened" = yes

fixture live "$GITHUB" '[]' "$(issues OPEN)"
start
check "a live plan still holds a task back when nothing landed" "$(said)" test "$opened" = no
check "the refusal says what decided it" "$(said)" grep -qiE 'AB-1\.md|live plan|tracker|status|is open|has it open' "$OUT"

fixture none "$GITHUB" '[]' "$(issues OPEN)"
start
check "a base that is open with no plan still refuses" "$(said)" test "$opened" = no
