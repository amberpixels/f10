# shellcheck shell=bash
# Functions release.sh sources, kept apart so scripts/release-lib_test.sh can drive them with a stubbed gh.

# the poll's budget; the test sets the interval to 0
release_poll_tries="${release_poll_tries:-24}"
release_poll_interval="${release_poll_interval:-5}"

# wait_for_run prints "<id> <sha> <conclusion>" of the release workflow run on cli/v<version>,
# or dies when it never appears. Right after the tag push gh lists no run yet, so an empty list
# must print nothing (// empty), or the loop takes "null null null" for a run.
wait_for_run() {
  local version="$1" run="" _
  for _ in $(seq 1 "$release_poll_tries"); do
    run="$(gh run list --workflow release.yml --branch "cli/v$version" --limit 1 \
      --json databaseId,headSha,conclusion \
      -q '.[0] // empty | "\(.databaseId) \(.headSha) \(.conclusion)"' 2>/dev/null || true)"
    [ -n "$run" ] && break
    sleep "$release_poll_interval"
  done
  [ -n "$run" ] || die "no release workflow run appeared for cli/v$version; main is not pushed"
  echo "$run"
}

# parse_release_args sets release_version, release_summary and release_yes from release.sh's arguments.
# --yes may come anywhere. Any other leading dash is refused, so a mistyped flag never becomes the commit subject.
# shellcheck disable=SC2034 # the caller reads the release_* variables
parse_release_args() {
  release_version="" release_summary="" release_yes=false
  local positional=()
  while [ $# -gt 0 ]; do
    case "$1" in
      --yes | -y) release_yes=true ;;
      -*) die "unknown option '$1'; the only option is --yes" ;;
      *) positional+=("$1") ;;
    esac
    shift
  done
  [ "${#positional[@]}" -le 2 ] || die "too many arguments; usage: just release X.Y.Z [\"<summary>\"] [--yes]"
  release_version="${positional[0]:-}"
  release_summary="${positional[1]:-}"
}
