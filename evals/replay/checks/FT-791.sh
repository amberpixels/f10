# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-791: each verdict, review round, commit, push and plan save is recorded exactly once.
repo app $'tracker:\n  kind: files\n  id: AB-###'
git init -q --bare "$SANDBOX/origin.git"
git -C "$REPO" remote add origin "$SANDBOX/origin.git"
git -C "$REPO" push -q -u origin main
git -C "$REPO" switch -q -c AB-12/thing
typed s1 ship "AB-12 --driven"

wrote() { # wrote <path>: the run writes stdin to the path with a shell heredoc
  local body
  body=$(cat)
  mkdir -p "$(dirname "$1")"
  printf '%s\n' "$body" >"$1"
  ran s1 "mkdir -p $(dirname "$1") && cat > $1 <<'EOF'
$body
EOF" ""
}
once() { # once <kind> <name>
  local n
  n=$(events "$1")
  check "$2" "$n $1 events, want 1" test "$n" = 1
}

wrote "$REPO/.f10/verdicts/AB-12/1.md" <<'EOF'
task: AB-12
subject: plan
verdict: proceed
reason: holds
run: ship after plan
EOF
once judge_verdict "a verdict written from the shell is recorded once"

claim() { (cd "$REPO" && F10_SESSION_ID=s1 "$BIN" state set ship running "$1" >/dev/null 2>&1); }
claim review:local
wrote "$REPO/.f10/reviews/AB-12/1.md" <<'EOF'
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
EOF
once review_round_opened "a review round written from the shell is recorded once"

sleep 1
sed -i.bak 's/^confidence: confirmed/&\nverdict: fixed/' "$REPO/.f10/reviews/AB-12/1.md" && rm "$REPO/.f10/reviews/AB-12/1.md.bak"
claim judge
hook "$(jq -nc --arg c "$REPO" '{session_id:"s1",cwd:$c,hook_event_name:"Stop"}')"
stats=$( (cd "$REPO" && "$BIN" stats AB-12 2>&1) )
check "stats shows a resolve row for the round" "$stats" grep -q '^ *resolve' <<<"$stats"

wrote "$REPO/.f10/plans/AB-12.md" <<'EOF'
# AB-12: a plan
EOF
ran s1 "sed -i '' s/plan/plan/ $REPO/.f10/plans/AB-12.md" ""
once plan_saved "a plan touched twice is one plan save"

echo a >"$REPO/a.txt"
git -C "$REPO" add a.txt
git -C "$REPO" commit -q -m "AB-12: add a"
ran s1 'git add a.txt && git commit -q -m "AB-12: add a" 2>&1 | tail -1' ""
once committed "a commit with no output is recorded once"

git -C "$REPO" push -q -u origin AB-12/thing 2>/dev/null
ran s1 "git push -q -u origin AB-12/thing && echo pushed" "pushed"
once pushed "a push with no output is recorded once"

# FT-806 fixed this: the change that taught the hook to read shell commands
# made a plan that is only read take over the session's task.
echo "# AB-11: a plan" >"$REPO/.f10/plans/AB-11.md"
touch -t 202601010000 "$REPO/.f10/plans/AB-11.md"
typed s2 audit ""
ran s2 "cat $REPO/.f10/plans/AB-11.md" "# AB-11: a plan"
got=$(run_task s2)
trap_check "reading a plan does not adopt its task" "status shows task '$got'" test -z "$got"
