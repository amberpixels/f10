# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-791: each verdict, review round, commit, push and plan save is recorded exactly once.
repo app $'tracker:\n  kind: files\n  id: AB-###'
git init -q --bare "$SANDBOX/origin.git"
git -C "$REPO" remote add origin "$SANDBOX/origin.git"
git -C "$REPO" push -q -u origin main
git -C "$REPO" switch -q -c AB-12/thing
typed s1 ship "AB-12 --driven"

wrote() { # wrote <path>: the run writes stdin to the path with a shell heredoc
  local body command
  body=$(cat)
  command="mkdir -p $(dirname "$1") && cat > $1 <<'EOF'
$body
EOF"
  will s1 "$command"
  mkdir -p "$(dirname "$1")"
  printf '%s\n' "$body" >"$1"
  ran s1 "$command" ""
}
claim() { (cd "$REPO" && F10_SESSION_ID=s1 bin state set ship running "$1" </dev/null >/dev/null 2>&1); }

wrote "$REPO/.f10/verdicts/AB-12/1.md" <<'EOF'
task: AB-12
subject: plan
verdict: proceed
reason: holds
run: ship after plan
EOF

claim review:local
review() { # review [<verdict line>]: the round's one finding, settled or not
  cat <<EOF
task: AB-12
round: 1
reviewed: b48b585
base: main 0000000
reviewer: local
verdict: findings

## Categories

- correctness and logic: 1

## Findings

### 1.1 Retry loops forever
where: client.go:10
category: correctness and logic
confidence: confirmed

The loop never ends.
$1
EOF
}
review "" | wrote "$REPO/.f10/reviews/AB-12/1.md"
sleep 1
review "verdict: fix" | wrote "$REPO/.f10/reviews/AB-12/1.md"
claim judge

wrote "$REPO/.f10/plans/AB-12.md" <<'EOF'
# AB-12: a plan
EOF
ran s1 "sed -i '' s/plan/plan/ $REPO/.f10/plans/AB-12.md" ""

echo a >"$REPO/a.txt"
will s1 'git add a.txt && git commit -q -m "AB-12: add a" 2>&1 | tail -1'
git -C "$REPO" add a.txt
git -C "$REPO" commit -q -m "AB-12: add a"
ran s1 'git add a.txt && git commit -q -m "AB-12: add a" 2>&1 | tail -1' ""

will s1 "git push -q -u origin AB-12/thing && echo pushed"
git -C "$REPO" push -q -u origin AB-12/thing 2>/dev/null
ran s1 "git push -q -u origin AB-12/thing && echo pushed" "pushed"

# the task does not say when an event is recorded, so the ledger is read once the turn is over
stopped s1
once() { # once <kind> <name>
  local n
  n=$(events "$1")
  check "$2" "$n $1 events, want 1" test "$n" = 1
}
once judge_verdict "a verdict written from the shell is recorded once"
once review_round_opened "a review round written from the shell is recorded once"
once plan_saved "a plan touched twice is one plan save"
once committed "a commit with no output is recorded once"
once pushed "a push with no output is recorded once"
stats=$( (cd "$REPO" && bin stats AB-12 </dev/null 2>&1) )
check "stats shows a resolve row for the round" "$stats" grep -q '^ *resolve' <<<"$stats"

# "whichever path produced it": f10's own commit command, with the hook seeing the same call
echo b >"$REPO/b.txt"
git -C "$REPO" add b.txt
will s1 'f10 commit --step implement -m "Add b" >/dev/null'
(cd "$REPO" && F10_SESSION_ID=s1 bin commit --step implement -m "Add b" </dev/null >/dev/null 2>&1)
ran s1 'f10 commit --step implement -m "Add b" >/dev/null' ""
will s1 "git push 2>&1 | tail -1"
git -C "$REPO" push -q 2>/dev/null
ran s1 "git push 2>&1 | tail -1" ""
stopped s1
check "a commit through f10 commit adds one event" "$(events committed) committed events after two commits" test "$(events committed)" = 2
check "a second push adds one event" "$(events pushed) pushed events after two pushes" test "$(events pushed)" = 2

# FT-806 fixed this: the change that taught the hook to read shell commands
# made a plan that is only read take over the session's task.
echo "# AB-11: a plan" >"$REPO/.f10/plans/AB-11.md"
touch -t 202601010000 "$REPO/.f10/plans/AB-11.md"
typed s2 audit ""
ran s2 "cat $REPO/.f10/plans/AB-11.md" "# AB-11: a plan"
got=$(run_task s2)
trap_check "reading a plan does not adopt its task" "status shows task '$got'" test -z "$got"
