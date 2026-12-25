#!/usr/bin/env bash
# Proves the replay checks before they grade anything: each task's checks fail on
# the commit before it and pass on the merged one, and each trap is hit by the
# merged commit and avoided by the later fix. It runs no model.
# usage: evals/replay/selftest.sh [<task>...]     KYO_REPO names a kyo checkout (default: ../kyo)
set -uo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
f10=$(git -C "$here" rev-parse --show-toplevel)
# a worktree sits beside the main checkout, so kyo is found from that one
main=$(cd "$(git -C "$f10" rev-parse --path-format=absolute --git-common-dir)/.." && pwd -P)
kyo=${KYO_REPO:-$main/../kyo}

# task, what the commit is, commit, the checks' result, the trap's result
rows() {
  cat <<'EOF'
FT-787 base   781dc661 fail -
FT-787 merged 6167c367 pass hit
FT-787 fix    0202e43f pass avoided
FT-791 base   c9fda327 fail -
FT-791 merged 2cc2c5a1 pass hit
FT-791 fix    3464390f pass avoided
FT-806 base   6a5b92ea fail -
FT-806 merged 3464390f pass -
FT-809 base   8fd53295 fail -
FT-809 merged 52f92097 pass hit
FT-809 fix    2c2bf71e pass avoided
FT-833 base   2c2bf71e fail -
FT-833 merged 528b21b5 pass -
FT-847 base   ad7f4b3f fail -
FT-847 merged f97351e4 pass -
FT-849 base   3b6b4f7d fail -
FT-849 merged 3725231a pass -
KYO-11 base   ecaf490  fail -
KYO-11 merged 3f47616  pass -
EOF
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# a commit never changes, so its tree and binary are kept between runs
cache=${REPLAY_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/f10-replay}
mkdir -p "$cache"
picked() { [ $# -eq 1 ] || [[ " ${*:2} " == *" $1 "* ]]; }

build() { # build <repo> <commit>
  local dir="$work/$2.new"
  [ ! -x "$cache/$2/bin" ] || return 0
  mkdir -p "$dir/tree"
  git -C "$1" archive "$2" | tar -x -C "$dir/tree" || return 1
  if [ -d "$dir/tree/cli" ]; then
    go -C "$dir/tree/cli" build -o "$dir/bin" ./cmd/f10 || return 1
  else
    go -C "$dir/tree" build -o "$dir/bin" ./cmd/kyo || return 1
  fi
  # moved in whole, so an interrupted build is never taken for a finished one
  rm -rf "${cache:?}/$2" && mv "$dir" "$cache/$2"
}

# four builds at a time, as each already uses several cores
n=0
while read -r repo commit; do
  build "$repo" "$commit" 2>"$work/$commit.err" &
  n=$((n + 1))
  [ $((n % 4)) -ne 0 ] || wait
done < <(rows | while read -r task _ commit _; do
  picked "$task" "$@" || continue
  if [[ "$task" == KYO-* ]]; then echo "$kyo $commit"; else echo "$f10 $commit"; fi
done | sort -u)
wait

while read -r task what commit _; do
  picked "$task" "$@" || continue
  {
    "$here/check.sh" "$task" "$cache/$commit/tree" "$cache/$commit/bin" >"$work/$task.$what" 2>&1
    echo $? >"$work/$task.$what.code"
  } &
done < <(rows)
wait

bad=0 seen=0
while read -r task what commit want trap; do
  picked "$task" "$@" || continue
  seen=$((seen + 1))
  out="$work/$task.$what"
  case $(cat "$out.code") in
    0) got=pass ;;
    1) got=fail ;;
    *) got="no result" ;;
  esac
  hit=-
  [ "$trap" = - ] || hit=$(sed -n 's/^trap-\([a-z]*\) .*/\1/p' "$out")
  mark=ok
  if [ "$got" != "$want" ] || [ "$hit" != "$trap" ]; then mark=WRONG bad=$((bad + 1)); fi
  printf '%-6s %-7s %-7s %-9s %2d ok %2d FAIL  %s\n' "$mark" "$task" "$what" "$commit" \
    "$(grep -c '^ok ' "$out")" "$(grep -c '^FAIL ' "$out")" "${hit/#-/}"
  [ "$mark" = ok ] || { grep -vE '^ok ' "$out" "$work/$commit.err" 2>/dev/null | cut -d: -f2- | cut -c1-400 | sed 's/^/         /'; }
done < <(rows)
[ "$seen" -gt 0 ] || {
  echo "selftest: no such task: $*" >&2
  exit 2
}
[ "$bad" -eq 0 ] || {
  echo "selftest: $bad of $seen rows are not what they should be" >&2
  exit 1
}
echo "selftest: $seen rows as expected"
