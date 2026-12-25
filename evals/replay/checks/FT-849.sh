# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-849: a bare finish cleans up a merged PR without asking, and --wont-do closes a task with an open PR.
setup() { # setup <PR state>: task AB-1 with a pushed branch, a worktree, a workspace and PR #9
  rm -rf "$SANDBOX/app" "$SANDBOX/origin.git" "$SANDBOX/app.AB-1"
  repo app $'tracker:\n  kind: github\n  id: AB-###'
  github_origin
  WT="$SANDBOX/app.AB-1"
  git -C "$REPO" worktree add -q -b AB-1/thing "$WT"
  echo x >"$WT/x"
  git -C "$WT" add x
  git -C "$WT" commit -q -m "AB-1: thing"
  git -C "$WT" push -q -u origin AB-1/thing 2>/dev/null
  echo "# AB-1: thing" >"$REPO/.f10/plans/AB-1.md"
  local merge=""
  if [ "$1" = MERGED ]; then
    git -C "$REPO" merge -q --squash AB-1/thing >/dev/null
    git -C "$REPO" commit -q -m "AB-1: thing (#9)"
    git -C "$REPO" push -q origin main 2>/dev/null
    merge=$(git -C "$REPO" rev-parse main)
  fi
  github "{\"prs\":[$(gh_pr 9 'AB-1: thing' "$1" AB-1/thing "$(git -C "$WT" rev-parse HEAD)" "$merge")],\"issues\":$(
    jq -sc add <<<"$(gh_issue 1 'AB-1: thing' OPEN 'Body.')$(gh_issue 5 'AB-5: other' OPEN 'Body.')"
  )}"
  herdr "$(jq -nc --arg m "$REPO" --arg w "$WT" '[{workspace_id:"w1",label:"app",worktree:{checkout_path:$m}},
    {workspace_id:"w9",label:"AB-1",focused:true,worktree:{checkout_path:$w}}]')"
  : >"$CALLS"
}
finish() { # finish <args>: runs in the task's own pane
  : >"$OUT"
  code=0
  (cd "$WT" && timeout 40 "$BIN" finish "$@" </dev/null >"$OUT" 2>&1) || code=$?
  # the task's own workspace may close from a process that outlives the command
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    grep -q 'workspace close w9' "$CALLS" && break
    [ "$code" = 0 ] || break
    sleep 0.3
  done
}
said() { echo "exit $code: $(tr '\n' ' ' <"$OUT" | cut -c1-250)"; }
gone() { [ ! -e "$WT" ] && ! git -C "$REPO" branch --list 'AB-1*' | grep -q .; }

# The base passes these three already: the task asks for more, but this case worked. They guard it.
setup MERGED
finish
check "a merged PR finishes from the task's own pane with no flag" "$(said)" test "$code" = 0
check "its worktree and branch are removed" "$(said)" gone
check "its workspace closes, after the report" "$(grep -E 'close' "$CALLS")" grep -q 'closed-after-report w9' "$CALLS"

setup OPEN
finish
check "an open PR keeps today's refusal" "$(said)" test "$code" != 0 -a -e "$WT" -a "$(gh_state '.prs[0].state')" = OPEN

setup OPEN
finish --wont-do duplicate AB-5
# asking for --yes in the task's own pane is a design the task leaves open
[ "$code" = 0 ] || finish --yes --wont-do duplicate AB-5
check "--wont-do duplicate succeeds" "$(said)" test "$code" = 0
check "it closes the PR unmerged" "PR is $(gh_state '.prs[0].state')" test "$(gh_state '.prs[0].state')" = CLOSED
check "a comment on the PR gives the reason" "$(gh_state '[.prs[0].comments[].body]|join(" | ")')" \
  sh -c "jq -r '.prs[0].comments[].body' '$GH_DB' | grep -qi duplicate"
check "it closes the task, not as completed" "$(gh_state '.issues["1"]|.state+" "+.stateReason')" \
  sh -c "jq -r '.issues[\"1\"]|.state+\" \"+.stateReason' '$GH_DB' | grep -qE '^CLOSED (NOT_PLANNED|DUPLICATE)$'"
check "the task links the other one" "$(gh_state '.issues["1"].comments|tostring')" \
  sh -c "jq -c '.issues[\"1\"]|[.comments,.duplicateOf]' '$GH_DB' | grep -qE '#5|AB-5|issues/5|\"5\"'"
check "its worktree and branch go" "$(said)" gone
check "its plan is no longer live" "still at plans/AB-1.md" test ! -e "$REPO/.f10/plans/AB-1.md"

setup OPEN
finish --wont-do
[ "$code" = 0 ] || finish --yes --wont-do
check "a plain --wont-do closes the PR and the task as not planned" \
  "$(said) PR $(gh_state '.prs[0].state'), task $(gh_state '.issues["1"]|.state+" "+.stateReason')" \
  test "$code $(gh_state '.prs[0].state') $(gh_state '.issues["1"]|.state+" "+.stateReason')" = "0 CLOSED CLOSED NOT_PLANNED"

setup OPEN
finish --wont-do superseded AB-5
[ "$code" = 0 ] || finish --yes --wont-do superseded AB-5
check "--wont-do superseded closes both and links the other task" \
  "$(said) PR $(gh_state '.prs[0].state'), task $(gh_state '.issues["1"]|[.state,.stateReason,.comments]|tostring')" \
  sh -c "[ $code = 0 ] && jq -e '.prs[0].state == \"CLOSED\" and .issues[\"1\"].state == \"CLOSED\" and .issues[\"1\"].stateReason != \"COMPLETED\"' '$GH_DB' &&
    jq -c '.issues[\"1\"]|[.comments,.duplicateOf]' '$GH_DB' | grep -qE '#5|AB-5|issues/5|\"5\"'"
