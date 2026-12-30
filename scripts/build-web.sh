#!/usr/bin/env bash
# Builds the pages the Go binaries embed: f10 web with its stylebook, the lab page and the eval
# report page. They are not committed, so every recipe that needs them calls this first. It does
# nothing when their sources have not changed.
#
# usage: scripts/build-web.sh                  build when a source changed or a page is missing
#        scripts/build-web.sh --force          build in any case
#        scripts/build-web.sh --tools          install the pinned packages alone
#        scripts/build-web.sh --newer <file>   exit 0 when a source is newer than <file>, else 1
#
# Exit codes: 1 the build failed, 3 no npm and no pages at all, 4 no npm and the pages are old.
# shellcheck disable=SC2310,SC2311 # checks and what they read are called in conditions on purpose, and macOS's bash has no inherit_errexit
set -euo pipefail

# the shim's callers read a path from stdout
exec 1>&2

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

# each folder commits only a .gitignore, which lets go:embed find it with no build; the build goes into app/
webui=cli/internal/webui/dist
labui=cli/internal/labui/dist
report=cli/cmd/f10eval/page

# release_pages.go in webui and labui names its share of these again, for the compiler to check
pages=(
  "$webui"/app/{index.html,design.html,frame.html,frame.js,sw.js,manifest.webmanifest}
  "$labui/app/index.html"
  "$report"/app/{page.js,page.css}
)

stamp=ts/.web-build
lock=ts/.web-lock
tmp=""

die() {
  echo "web: $*"
  exit 1
}

# sources lists what the pages are built from. vitest writes its cache under ts/web/node_modules
# on every run, so no node_modules counts.
sources() {
  find ts/web ts/gen docs/design-system ts/package.json ts/package-lock.json ts/tsconfig.json scripts/build-web.sh \
    -name node_modules -prune -o -type f "$@" -print
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

fingerprint() {
  local list=() file
  while IFS= read -r file; do list+=("$file"); done < <(sources | LC_ALL=C sort)
  sha256 "${list[@]}" | sha256 | awk '{ print $1 }'
}

complete() {
  local page
  for page in "$@"; do [ -s "$page" ] || return 1; done
}

current() { [ "$(cat "$stamp" 2>/dev/null)" = "$1" ] && complete "${pages[@]}"; }

# sweep drops what an older build left beside app/, which the binary would embed too
sweep() {
  find "$webui" "$labui" "$report" -mindepth 1 -maxdepth 1 ! -name .gitignore ! -name app -exec rm -rf {} +
}

release() {
  [ -z "$tmp" ] || rm -rf "$tmp"
  [ "$(readlink "$lock" 2>/dev/null)" != "$$" ] || rm -f "$lock"
}

# acquire waits while another run in this checkout installs or builds. The lock is a link that
# names its owner's pid, so taking it and naming the owner is one step.
acquire() {
  local owner start="$SECONDS" said=false
  trap release EXIT
  until ln -s "$$" "$lock" 2>/dev/null; do
    owner="$(readlink "$lock" 2>/dev/null || true)"
    if [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null; then
      # one run at a time removes a dead owner's lock, or a slow one would remove its successor's
      if mkdir "$lock.stale" 2>/dev/null; then
        [ "$(readlink "$lock" 2>/dev/null)" != "$owner" ] || rm -f "$lock"
        rmdir "$lock.stale"
        continue
      fi
    fi
    # a pid can be reused, so a lock left by a killed run may name a process that never lets go
    if [ $((SECONDS - start)) -ge "${F10_WEB_LOCK_LIMIT:-300}" ]; then
      die "process ${owner:-unknown} still holds the build; if it is no build, remove $lock and $lock.stale"
    elif ! $said && [ $((SECONDS - start)) -ge 5 ]; then
      echo "web: waiting for the build that process ${owner:-unknown} runs here ($lock)"
      said=true
    fi
    sleep 0.2
  done
}

# install puts in the pinned packages, only when the lock file moved since the last install. No
# package's install script runs: the release job builds here with a token that can write.
install() {
  if [ ! -f ts/node_modules/.package-lock.json ] || [ ts/package-lock.json -nt ts/node_modules/.package-lock.json ]; then
    npm --prefix ts ci --ignore-scripts --no-audit --no-fund --silent || die "npm ci in ts/ failed"
  fi
}

vite() {
  local config="$1" out="$2"
  shift 2
  (cd ts && npx vite build --config "web/$config" --logLevel warn --outDir "$tmp/$out" "$@") ||
    die "vite build of ts/web/$config failed"
}

build() {
  local dir page
  tmp="$(mktemp -d "$root/ts/.web-tmp.XXXXXX")"
  vite vite.config.ts "$webui/app" --emptyOutDir
  vite frame.vite.config.ts "$webui/app"
  vite design.vite.config.ts "$webui/app"
  vite report.vite.config.ts "$report/app" --emptyOutDir
  vite lab.vite.config.ts "$labui/app" --emptyOutDir
  for page in "${pages[@]}"; do
    [ -s "$tmp/$page" ] || die "the build made no $page"
  done

  # the stamp goes first and comes back last, so a run cut short here builds again
  rm -f "$stamp"
  for dir in "$webui" "$labui" "$report"; do
    rm -rf "${dir:?}/app"
    mv "$tmp/$dir/app" "$dir/app"
  done
  echo "$1" >"$stamp"
}

force=false
case "${1:-}" in
  "") ;;
  --force) force=true ;;
  --newer)
    [ -n "$(sources -newer "$2")" ]
    exit
    ;;
  --tools)
    command -v npm >/dev/null 2>&1 || die "npm is not installed; install Node"
    acquire
    install
    exit
    ;;
  *) die "unknown argument $1" ;;
esac

sweep
if ! $force && current "$(fingerprint)"; then exit 0; fi

if ! command -v npm >/dev/null 2>&1; then
  for page in "${pages[@]}"; do
    if [ -e "$page" ]; then
      echo "web: the built pages are older than their source, and npm is not installed to build them; install Node"
      exit 4
    fi
  done
  echo "web: f10 web is not built, and npm is not installed to build it; install Node"
  exit 3
fi

acquire
# read again under the lock: the run this one waited for may have built the same source
print="$(fingerprint)"
if ! $force && current "$print"; then exit 0; fi
install
build "$print"
