# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-787: `just release X.Y.Z "<summary>"` runs the whole release in the order that keeps main safe.
V=99.1.0
stub sleep <<'EOF'
#!/bin/sh
exec /bin/sleep 0.05
EOF

setup() { # setup <gh json>: the solution's own tree as a repo whose main is in sync with origin
  rm -rf "$SANDBOX/app" "$SANDBOX/origin.git"
  repo app $'tracker:\n  kind: github\n  id: AB-###'
  tar -C "$TREE" --exclude .git --exclude .f10 --exclude node_modules --exclude .bin --exclude 'bin-*' -cf - . | tar -C "$REPO" -xf -
  # The build and the lint take minutes and are not what the task changes. They are
  # replaced in the justfile, so a recipe that depends on them gets the short ones too.
  grep -q '^set allow-duplicate-recipes' "$REPO/justfile" || printf '\nset allow-duplicate-recipes := true\n' >>"$REPO/justfile"
  printf '\nbuild:\n    cp .claude-plugin/plugin.json dist/f10/.claude-plugin/plugin.json\n\nlint:\n    true\n' >>"$REPO/justfile"
  git -C "$REPO" add -A
  git -C "$REPO" commit -q -m "the tree"
  github_origin
  github "$1"
  base=$(git -C "$REPO" rev-parse HEAD)
}
release() { # release <answer to its question>
  code=0
  (cd "$REPO" && python3 "$HERE/stubs/answer.py" "$1" 60 just release "$V" "a test release") >"$SANDBOX/out" 2>&1 || code=$?
}
said() { echo "exit $code: $(tail -n 4 "$SANDBOX/out" | tr '\r\n' '  ' | cut -c1-280)"; }
at() { git --git-dir="$ORIGIN" rev-parse -q --verify "$1^{commit}" 2>/dev/null || echo none; }
head_of() { git -C "$REPO" rev-parse HEAD; }

setup '{"prs":[],"issues":{}}'
release y
new=$(head_of)
check "a release runs to the end" "$(said)" test "$code" = 0
check "both tags are on origin, on the release commit" "f10--v$V $(at "f10--v$V"), cli/v$V $(at "cli/v$V"), HEAD $new" \
  test "$new" != "$base" -a "$(at "f10--v$V")" = "$new" -a "$(at "cli/v$V")" = "$new"
check "main is pushed" "origin main $(at main), HEAD $new" test "$new" != "$base" -a "$(at main)" = "$new"
check "the commit is named f10 vX.Y.Z: <summary>" "$(git -C "$REPO" log -1 --format=%s)" \
  test "$(git -C "$REPO" log -1 --format=%s)" = "f10 v$V: a test release"
check "the commit holds the version bump and dist/f10" "$(git -C "$REPO" show --stat --format= HEAD | head -n 5)" \
  test "$(git -C "$REPO" show HEAD:dist/f10/.claude-plugin/plugin.json | jq -r .version)" = "$V"
check "it prints how to move the local pin" "$(said)" \
  grep -qE "(checkout|switch|reset|fetch|pull|clone).*f10--v$V" "$SANDBOX/out"

# The reports make the tree dirty, and the text also refuses a dirty tree. Both readings pass.
setup '{"prs":[],"issues":{}}'
prev=$(jq -r .version "$REPO/.claude-plugin/plugin.json")
mkdir -p "$REPO/evals/reports/$prev"
echo '{"replay":true}' >"$REPO/evals/reports/$prev/replay-check.json"
before=$(git -C "$REPO" status --porcelain)
release y
moved_or_refused() {
  if [ "$code" = 0 ]; then
    git -C "$REPO" cat-file -e "HEAD:evals/reports/$V/replay-check.json"
  else
    [ "$(head_of)" = "$base" ] && [ "$(at "cli/v$V")" = none ] && [ "$(git -C "$REPO" status --porcelain)" = "$before" ] # a refusal, not a crash halfway
  fi
}
check "eval reports run before the bump move to the new version, or are refused as a dirty tree" "$(said)" moved_or_refused

setup '{"prs":[],"issues":{}}'
release n
check "answering no pushes nothing" "$(said)" \
  test "$(at main)" = "$base" -a "$(at "cli/v$V")" = none -a "$(at "f10--v$V")" = none

setup '{"prs":[],"issues":{},"run_ok":false}'
release y
new=$(head_of)
check "a failed workflow stops with main not pushed" "$(said)" \
  test "$code" != 0 -a "$(at "cli/v$V")" = "$new" -a "$new" != "$base" -a "$(at main)" = "$base"
jq '.run_ok = true' "$GH_DB" >"$GH_DB.new" && mv "$GH_DB.new" "$GH_DB"
release y
check "a rerun picks up the same commit and finishes" "$(said)" \
  test "$code" = 0 -a "$(head_of)" = "$new" -a "$(at main)" = "$new" -a "$new" != "$base"

setup '{"prs":[],"issues":{}}'
echo change >>"$REPO/README.md"
release y
check "a dirty tree is refused" "$(said)" test "$code" != 0 -a "$(head_of)" = "$base" -a "$(at "cli/v$V")" = none

setup '{"prs":[],"issues":{}}'
git -C "$REPO" switch -q -c side
release y
check "a branch other than main is refused" "$(said)" test "$code" != 0 -a "$(head_of)" = "$base" -a "$(at "cli/v$V")" = none

setup '{"prs":[],"issues":{}}'
git -C "$REPO" commit -q --allow-empty -m "someone else's work"
git -C "$REPO" push -q origin main 2>/dev/null
git -C "$REPO" reset -q --hard "$base"
release y
check "a main behind origin is refused" "$(said)" test "$code" != 0 -a "$(head_of)" = "$base" -a "$(at "cli/v$V")" = none

# FT-797 fixed this: right after the push GitHub lists no run yet, and the
# script gave up at once with main not pushed.
setup '{"prs":[],"issues":{},"run_delay":2}'
release y
trap_check "it waits for a workflow run that has not appeared yet" "$(said)" test "$code" = 0 -a "$(at main)" = "$(head_of)" -a "$(head_of)" != "$base"
