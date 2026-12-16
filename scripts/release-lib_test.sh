#!/usr/bin/env bash
# Drives wait_for_run with a stub gh that answers from a queue of canned run lists, one per call, and parse_release_args with argument lists.
set -euo pipefail
shopt -s inherit_errexit

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# the stub answers call n with the file $STUB_DIR/<n>, or the last one when the queue runs out,
# and applies the -q query with jq as gh's built-in gojq would
cat >"$tmp/gh" <<'STUB'
#!/usr/bin/env bash
n=$(($(cat "$STUB_DIR/calls" 2>/dev/null || echo 0) + 1))
echo "$n" >"$STUB_DIR/calls"
answer="$STUB_DIR/$n"
[ -f "$answer" ] || answer="$(find "$STUB_DIR" -name '[0-9]*' | sort -n | tail -n 1)"
q=""
while [ $# -gt 0 ]; do
  [ "$1" = -q ] && q="$2"
  shift
done
jq -r "$q" <"$answer"
STUB
chmod +x "$tmp/gh"
export PATH="$tmp:$PATH"

die() {
  echo "release: $*" >&2
  exit 1
}
release_poll_interval=0
# shellcheck source=scripts/release-lib.sh
source "$here/release-lib.sh"

failed=0
check() {
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want '$3', got '$2'" >&2
    failed=1
  fi
}

# stub sets the canned answers for the next case, one argument per call
stub() {
  STUB_DIR="$(mktemp -d "$tmp/case.XXXXXX")"
  export STUB_DIR
  local i=1
  for answer in "$@"; do
    echo "$answer" >"$STUB_DIR/$i"
    i=$((i + 1))
  done
}

sha=0123456789abcdef0123456789abcdef01234567

stub '[]' "[{\"databaseId\":7,\"headSha\":\"$sha\",\"conclusion\":\"success\"}]"
got="$(wait_for_run 1.2.3 2>&1)"
check "no run yet, then a finished run: polls again" "$got" "7 $sha success"
check "no run yet, then a finished run: two polls" "$(cat "$STUB_DIR/calls")" 2

stub "[{\"databaseId\":7,\"headSha\":\"$sha\",\"conclusion\":\"\"}]"
got="$(wait_for_run 1.2.3 2>&1)"
check "a run in progress: returned with an empty conclusion" "$got" "7 $sha "

stub '[]'
# die exits the command substitution, so set -e is off just to read its status
set +e
got="$(release_poll_tries=3 wait_for_run 1.2.3 2>&1)"
status=$?
set -e
check "no run ever: dies" "$got" "release: no release workflow run appeared for cli/v1.2.3; main is not pushed"
check "no run ever: exits non-zero" "$status" 1
check "no run ever: polls every try" "$(cat "$STUB_DIR/calls")" 3

# each case parses in a subshell and prints what it set, so a die reads the same way as a parse
parsed() {
  (
    parse_release_args "$@"
    echo "$release_version|$release_summary|$release_yes"
  ) 2>&1
}
set +e
check "version only" "$(parsed 1.2.3)" "1.2.3||false"
check "version and summary" "$(parsed 1.2.3 "a summary")" "1.2.3|a summary|false"
check "--yes after the version" "$(parsed 1.2.3 --yes)" "1.2.3||true"
check "--yes after the summary" "$(parsed 1.2.3 "a summary" --yes)" "1.2.3|a summary|true"
check "--yes before the summary" "$(parsed 1.2.3 --yes "a summary")" "1.2.3|a summary|true"
check "-y" "$(parsed -y 1.2.3)" "1.2.3||true"
check "an unknown option dies naming --yes" "$(parsed 1.2.3 --force)" "release: unknown option '--force'; the only option is --yes"
check "a summary starting with a dash dies" "$(parsed 1.2.3 -oops)" "release: unknown option '-oops'; the only option is --yes"
check "a third positional dies" "$(parsed 1.2.3 a b)" 'release: too many arguments; usage: just release X.Y.Z ["<summary>"] [--yes]'
parsed 1.2.3 a b >/dev/null
check "a third positional exits non-zero" "$?" 1
set -e

exit "$failed"
