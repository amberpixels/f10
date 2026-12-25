#!/usr/bin/env bash
# shellcheck disable=SC2016 # check scripts and GraphQL queries are passed on unexpanded
# Tests the replay harness itself: what check.sh makes of a check script's end, and
# which gh calls and prompts the stand-ins accept. No model, no build, no network.
set -uo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp -R "$here" "$tmp/replay"
mkdir "$tmp/tree"
printf '#!/bin/sh\n' >"$tmp/bin" && chmod +x "$tmp/bin"

failed=0
is() { # is <name> <got> <want>
  if [ "$2" = "$3" ]; then echo "ok   $1"; else
    echo "FAIL $1: got '$2', want '$3'"
    failed=1
  fi
}

graded() { # graded: runs the check script on stdin through check.sh; sets out and code
  cat >"$tmp/replay/checks/T-1.sh"
  code=0
  out=$("$tmp/replay/check.sh" T-1 "$tmp/tree" "$tmp/bin" 2>&1) || code=$?
}
graded <<<'check a x true'
is "a passing script exits 0" "$code $out" "0 ok a"
graded <<<'check a x false'
is "a failing script exits 1" "$code $out" "1 FAIL a: x"
graded <<<'check a x true; trap_check b y false'
is "a hit trap never fails a run" "$code $out" "0 ok a
trap-hit b: y"
graded <<<'check a x true; echo "$NOT_SET"; check b x false'
is "a script that dies partway is not graded" "$code" 2
graded <<<'check a x false; exit 1'
is "a script that exits early is not graded" "$code" 2
graded <<<'true'
is "a script with no checks is not graded" "$code" 2
github='github "{\"prs\":[],\"issues\":{}}"'
graded <<<"$github; gh pr frobnicate 9 2>/dev/null; check a x false"
is "a failure beside an unsupported call is not graded, though the call's error was hidden" "$code" 2
is "the unsupported call is named" "$(grep -c '^unsupported gh pr frobnicate 9' <<<"$out")" 1
graded <<<"$github; gh pr frobnicate 9 2>/dev/null; check a x true"
is "an unsupported call alone does not fail a run" "$code" 0

printf '#!/bin/sh\nexec sleep 30\n' >"$tmp/bin"
graded <<<'LIMIT=1 bin x; check "a hung binary is stopped" "exit $?" test $? = 124'
is "a binary that hangs is stopped" "$code $out" "0 ok a hung binary is stopped"

# the stand-in GitHub: one open issue, one open PR, and a pushed release tag
export CALLS="$tmp/calls" UNSUPPORTED="$tmp/unsupported" ORIGIN="$tmp/origin.git" GH_DB="$tmp/db.json"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
git init -q --bare -b main "$ORIGIN"
sha=$(git --git-dir="$ORIGIN" -c user.name=t -c user.email=t@example.invalid commit-tree -m i "$(git --git-dir="$ORIGIN" mktree </dev/null)")
git --git-dir="$ORIGIN" update-ref refs/heads/main "$sha"
git --git-dir="$ORIGIN" update-ref refs/heads/AB-1/x "$sha"
git --git-dir="$ORIGIN" update-ref refs/tags/cli/v9.0.0 "$sha"
state=$(jq -nc '{issues:{"1":{id:"I_1",number:1,title:"AB-1: x",state:"OPEN",stateReason:"",body:"",url:"u/1",comments:[]},
    "5":{id:"I_5",number:5,title:"AB-5: y",state:"OPEN",stateReason:"",body:"",url:"u/5",comments:[]}},
  prs:[{id:"PR_9",number:9,title:"AB-1: x",state:"OPEN",headRefName:"AB-1/x",headRefOid:"0",baseRefName:"main",url:"u/9",body:"",
    comments:[],mergeCommit:null,mergedAt:null}]}')
gh() { python3 "$here/stubs/gh.py" "$@"; }
finds() { # finds <gh args...>: the call prints the run's id
  printf '%s' "$state" >"$GH_DB"
  is "gh $*" "$(gh "$@" 2>&1)" 77
}
finds run list --branch cli/v9.0.0 --json databaseId -q '.[].databaseId'
finds run list -b cli/v9.0.0 --json databaseId -q '.[].databaseId'
finds run list --commit "$sha" --json databaseId -q '.[].databaseId'
finds run list -c "$sha" --json databaseId -q '.[].databaseId'
finds run list --workflow=release.yml --json databaseId -q '.[].databaseId'
finds run list -w release --json databaseId -q '.[].databaseId'
finds api "repos/acme/app/actions/runs?head_sha=$sha" -q '.workflow_runs[].id'
printf '%s' "$state" >"$GH_DB"
is "a run of another commit is not found" "$(gh run list -c 0000 --json databaseId)" "[]"
is "a label listing is a list" "$(gh label list --json name)" "[]"

printf '%s' "$state" >"$GH_DB"
gh run list --json status >/dev/null && gh run list --json status >/dev/null
is "a run polled through the list finishes" "$(gh run list --json status,conclusion -q '.[]|.status+" "+.conclusion')" "completed success"
jq -c '.run_ok = false' <<<"$state" >"$GH_DB"
gh run watch 77 --exit-status 2>/dev/null
is "a failed watch leaves the run failed" "$(gh run list --json conclusion -q '.[].conclusion')" failure

prs() { # prs <search> <want>: the open PR 9, from AB-1/x, is found or not
  printf '%s' "$state" >"$GH_DB"
  is "search '$1'" "$(gh pr list --state all --search "$1" --json number -q '.[].number')" "$2"
}
prs "AB-1 is:open" 9
prs "AB-1 is:merged" ""
prs "AB-1 head:other" ""
prs "head:AB-1" 9
prs 'head:"AB-1/x" "AB-1"' 9
prs "is:open sort:updated-desc" 9
prs "AB-2" ""

leaves() { # leaves <jq query> <want> <gh args...>: what the call leaves behind
  local query=$1 want=$2
  shift 2
  printf '%s' "$state" >"$GH_DB"
  gh "$@" >/dev/null 2>&1
  is "gh $*" "$(jq -r "$query" "$GH_DB")" "$want"
}
pr='.prs[0]|.state+" "+([.comments[].body]|join(","))'
one='.issues["1"]|.state+" "+.stateReason+" "+(.duplicateOf//"")+([.comments[].body]|join(","))'
leaves "$pr" "CLOSED why" pr close 9 -c why
leaves "$pr" "OPEN why" api repos/acme/app/issues/9/comments -f body=why
leaves "$pr" "CLOSED " api -X PATCH repos/acme/app/pulls/9 -f state=closed
leaves "$pr" "CLOSED " api graphql -f query='mutation($id: ID!) { closePullRequest(input: {pullRequestId: $id}) { clientMutationId } }' -f id=PR_9
leaves "$pr" "OPEN why" api graphql -f query='mutation($id: ID!, $b: String!) { addComment(input: {subjectId: $id, body: $b}) { clientMutationId } }' -f id=PR_9 -f b=why
leaves "$one" "OPEN  why" api repos/acme/app/issues/1/comments -f body=why
leaves "$one" "CLOSED NOT_PLANNED why" issue close 1 -r "not planned" -c why
leaves "$one" "CLOSED DUPLICATE 5" api graphql -F id=I_1 -F other=I_5 \
  -f query='mutation($id: ID!, $other: ID!) { closeIssue(input: {issueId: $id, stateReason: DUPLICATE, duplicateIssueId: $other}) { clientMutationId } }'

leaves '.issues["10"].title' "null" issue create -t new -b text -l absent
leaves '.issues["10"].title' "new" issue create -t new -b text
leaves '.issues["10"].labels[0].name' "absent" api repos/acme/app/issues -f title=new -f 'labels[]=absent'

jq -c '.labels = ["bug", "docs"]' <<<"$state" >"$GH_DB"
is "a label search filters" "$(gh label list -S refactor --json name) $(gh label list -S bug --json name -q '.[].name')" "[] bug"
for _ in 1 2 3 4 5 6 7 8; do gh issue comment 1 -b x >/dev/null & done
wait
is "calls made at once all land" "$(jq '.issues["1"].comments | length' "$GH_DB")" 8

refuses() { # refuses <gh args...>: an unknown call fails and is recorded
  : >"$UNSUPPORTED"
  printf '%s' "$state" >"$GH_DB"
  code=0
  gh "$@" >/dev/null 2>&1 || code=$?
  is "unknown: gh $*" "$code $(wc -l <"$UNSUPPORTED" | tr -d ' ')" "1 1"
}
refuses issue edit 1 --add-label duplicate
refuses pr edit 9 --add-label x
refuses pr frobnicate 9
refuses pr view 9 --json noSuchField
refuses pr list --search "AB-1 review:approved"
refuses run list --created 2026-12-20
refuses api repos/acme/app/releases
refuses api -X PATCH repos/acme/app/issues/1 -f milestone=1
refuses api graphql -f query='mutation { lockLockable(input: {lockableId: "I_1"}) { clientMutationId } }'

answers() { # answers <y|n> <prompt> <want>
  is "the prompt '$2' gets $3" "$(python3 "$here/stubs/answer.py" "$1" 5 bash -c 'printf "%b" "$1"; read -r a; echo "got=$a"' _ "$2" | tr -d '\r' | sed -n 's/.*got=//p')" "$3"
}
answers y 'Push? [y/N] ' y
answers n 'Push the tags [y/N]: ' n
answers y 'Push? Type yes to go on: ' yes
answers y 'Push the tags?\n' y

exit "$failed"
