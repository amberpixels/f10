#!/usr/bin/env bash
# The whole f10 release. Main moves only after the tags' workflow attached the binaries,
# because the installed plugin downloads its binary by version. Each step checks its own result, so a rerun resumes.
# usage: scripts/release.sh X.Y.Z "<summary>" [--yes]
# --yes answers the one question before the push, for a release already approved where no terminal can ask it.
set -euo pipefail
shopt -s inherit_errexit

die() {
  echo "release: $*" >&2
  exit 1
}
say() { echo "release: $*"; }
# shellcheck source=scripts/release-lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/release-lib.sh"

parse_release_args "$@"
version="$release_version"
summary="$release_summary"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "'$version' is not X.Y.Z"

cd "$(git rev-parse --show-toplevel)"
manifest=.claude-plugin/plugin.json
tags=("f10--v$version" "cli/v$version")
moved=()

plugin_version() {
  sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$manifest" | head -n 1
}

# remote_sha prints the commit a tag names on origin, peeled, or nothing when absent.
remote_sha() {
  git ls-remote origin "refs/tags/$1" "refs/tags/$1^{}" | tail -n 1 | cut -f 1
}

# 1. preflight: resume is decided first, so a rerun after any step lands here too
[ "$(git symbolic-ref --short HEAD 2>/dev/null)" = main ] || die "not on main"
git fetch --quiet origin main
ahead="$(git rev-list --count origin/main..HEAD)"
behind="$(git rev-list --count HEAD..origin/main)"
[ "$behind" = 0 ] || die "main is $behind commit(s) behind origin/main; pull first"

subject="$(git log -1 --format=%s)"
current="$(plugin_version)"
resume=false
if [[ "$subject" == "f10 v$version: "* ]] && [ "$current" = "$version" ]; then
  resume=true
  [ "$ahead" -le 1 ] || die "main is $ahead commits ahead of origin/main; only the release commit may be"
  [ -z "$(git status --porcelain)" ] || die "the tree is not clean"
  say "resuming: HEAD is the release commit for $version"
else
  [ "$ahead" = 0 ] || die "main is $ahead commit(s) ahead of origin/main and HEAD is not the $version release commit"
  [ -n "$summary" ] || die "a summary is required: just release $version \"<summary>\" [--yes]"
  # the previous version comes from HEAD, so a run that stopped after the bump reads the same one
  prev="$(git show "HEAD:$manifest" | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  [ "$prev" != "$version" ] || die "HEAD already carries $version, but is not its release commit"
  evals_dir="evals/reports/$prev/"
  # evals run before the bump wrote under the previous version; that is the only dirt allowed,
  # plus what the build makes when a run for this version stopped after its bump
  allowed=(-e "^.. $evals_dir")
  if [ "$current" = "$version" ]; then
    allowed+=(-e "^.. $manifest\$" -e '^.. dist/f10/' -e "^.. evals/reports/$version/")
    say "resuming: a run for $version stopped after its bump; building again"
  fi
  dirty="$(git status --porcelain --untracked-files=all | grep -v "${allowed[@]}" || true)"
  [ -z "$dirty" ] || die "the tree is not clean:"$'\n'"$dirty"
  # check the reports to move before anything changes, so step 3 cannot stop a bumped tree
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    status="${line:0:2}" path="${line:3}"
    name="${path#"$evals_dir"}"
    case "$status" in
      '??' | ' M' | 'M ' | 'MM') ;;
      *) die "unexpected change '$status' in $path" ;;
    esac
    [[ "$name" == *.json && "$name" != */* ]] || die "unexpected file $path"
    [ ! -e "evals/reports/$version/$name" ] || die "evals/reports/$version/$name already exists"
  done < <(git status --porcelain --untracked-files=all -- "$evals_dir")
fi

if ! $resume; then
  # 2. bump, build, lint
  just release-build "$version"

  # 3. move the reports evals wrote before the bump under the release they tested;
  # the previous release's committed reports are restored from HEAD
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    status="${line:0:2}" path="${line:3}"
    name="${path#"$evals_dir"}"
    dest="evals/reports/$version"
    mkdir -p "$dest"
    cp "$path" "$dest/$name"
    if [ -d "${path%.json}" ]; then
      mv "${path%.json}" "$dest/${name%.json}"
    fi
    if [ "$status" = '??' ]; then rm "$path"; fi
    moved+=("$name")
  done < <(git status --porcelain --untracked-files=all -- "$evals_dir")
  if [ "${#moved[@]}" -gt 0 ]; then
    if [ -n "$(git ls-files -- "$evals_dir")" ]; then
      git checkout --quiet HEAD -- "$evals_dir"
    fi
    say "moved ${#moved[@]} eval report(s) to evals/reports/$version: ${moved[*]}"
  fi

  # 4. commit what the release made, and nothing else
  stray="$(git status --porcelain --untracked-files=all |
    grep -v -e "^.. $manifest\$" -e '^.. dist/f10/' -e "^.. evals/reports/$version/" || true)"
  [ -z "$stray" ] || die "the build left changes outside the release:"$'\n'"$stray"
  git add -A -- "$manifest" dist/f10
  if [ -d "evals/reports/$version" ]; then git add -A -- "evals/reports/$version"; fi
  git commit --quiet -m "f10 v$version: $summary"
  say "committed $(git rev-parse --short HEAD)"
fi

# 5. tags: reused when they already point at HEAD, here and on origin, refused otherwise
head="$(git rev-parse HEAD)"
to_push=()
for tag in "${tags[@]}"; do
  local_sha="$(git rev-parse -q --verify "refs/tags/$tag^{commit}" || true)"
  if [ -z "$local_sha" ]; then
    git tag "$tag" HEAD
  elif [ "$local_sha" != "$head" ]; then
    die "tag $tag exists on ${local_sha:0:8}, not HEAD; look at it before releasing"
  fi
  remote="$(remote_sha "$tag")"
  if [ -z "$remote" ]; then
    to_push+=("$tag")
  elif [ "$remote" != "$head" ]; then
    die "origin's tag $tag is on ${remote:0:8}, not HEAD; look at it before releasing"
  fi
done

main_pushed=false
[ "$(git rev-parse origin/main)" = "$head" ] && main_pushed=true

# 6. one question before anything leaves the machine, answered up front by --yes
if [ "${#to_push[@]}" -gt 0 ] || ! $main_pushed; then
  echo
  echo "About to release f10 $version ($(git rev-parse --short HEAD): $(git log -1 --format=%s))"
  [ "${#to_push[@]}" -eq 0 ] || echo "  push tags        ${to_push[*]}"
  echo "  wait for         the release workflow on cli/v$version"
  $main_pushed || echo "  then push        main"
  [ "${#moved[@]}" -eq 0 ] || echo "  eval reports     ${moved[*]}"
  if $release_yes; then
    echo 'Push? yes (--yes)'
  else
    printf 'Push? [y/N] '
    answer=""
    { read -r answer </dev/tty; } 2>/dev/null ||
      die "no terminal to ask on; run it from a terminal, or pass --yes once the release is approved"
    [[ "$answer" =~ ^[yY] ]] || die "stopped before any push; rerun to go on"
  fi
fi

# 7. push the tags
if [ "${#to_push[@]}" -gt 0 ]; then
  git push origin "${to_push[@]/#/refs/tags/}"
fi

# 8. wait for the release workflow; main stays put when it fails
# a bare assignment, so set -e stops the script when wait_for_run dies in its subshell
run="$(wait_for_run "$version")"
read -r run_id run_sha run_conclusion <<<"$run"
[ "$run_sha" = "$head" ] || die "the release run $run_id built ${run_sha:0:8}, not HEAD; main is not pushed"
if [ "$run_conclusion" != success ]; then
  if ! gh run watch "$run_id" --exit-status; then
    die "the release workflow failed: $(gh run view "$run_id" --json url -q .url)
main is not pushed; fix it, rerun the workflow, then rerun just release $version"
  fi
fi
say "the release workflow attached the binaries"

# 9. push main
if $main_pushed; then
  say "main was already pushed; the release is complete"
else
  git push origin refs/heads/main:refs/heads/main
fi

# 10. moving the pin changes what every Claude Code session on this machine runs, so it stays by hand
cat <<EOF

f10 $version is released. To run it here, move the local install's pin:

  git -C ~/.f10/stable/f10 fetch --tags && git -C ~/.f10/stable/f10 checkout f10--v$version
  claude plugin marketplace update amberpixels
  claude plugin update f10@amberpixels    # then restart Claude Code
EOF
