#!/usr/bin/env bash
# Drives build-web.sh in a small copy of the layout, where stub npm and npx count their calls and
# the stub build writes the pages from the sources.
set -euo pipefail
shopt -s inherit_errexit

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(cd "$(mktemp -d)" && pwd)"
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/bin" "$tmp/tools" "$tmp/repo"
# the tools alone, so a real npm never takes part and can be taken away
for tool in awk bash cat dirname find grep kill ln ls mkdir mktemp mv perl readlink rm rmdir sed sha256sum shasum sleep sort touch; do
  if path="$(type -P "$tool")"; then ln -s "$path" "$tmp/tools/$tool"; fi
done
cat >"$tmp/bin/npm" <<STUB
#!/usr/bin/env bash
echo "npm \$*" >>"$tmp/calls"
mkdir -p "$tmp/repo/ts/node_modules"
touch "$tmp/repo/ts/node_modules/.package-lock.json"
STUB
# args: vite build --config web/<name> --logLevel warn --outDir <dir> [--emptyOutDir]
cat >"$tmp/bin/npx" <<STUB
#!/usr/bin/env bash
echo "\$4" >>"$tmp/calls"
[ ! -e "$tmp/broken" ] || exit 1
[ ! -e "$tmp/slow" ] || sleep 0.3
mkdir -p "\$8"
case "\$4" in
  web/vite.config.ts) files="index.html frame.html sw.js manifest.webmanifest" ;;
  web/frame.*) files="frame.js" ;;
  web/design.*) files="design.html" ;;
  web/report.*) files="page.js page.css" ;;
  web/lab.*) files="index.html" ;;
esac
for f in \$files; do cat web/src/app.ts >"\$8/\$f"; done
STUB
chmod +x "$tmp/bin/npm" "$tmp/bin/npx"

cd "$tmp/repo"
mkdir -p scripts ts/web/src ts/gen docs/design-system
cp "$here/build-web.sh" scripts/
echo one >ts/web/src/app.ts
echo gen >ts/gen/api.ts
echo '# design' >docs/design-system/README.md
for f in package.json package-lock.json tsconfig.json; do echo '{}' >"ts/$f"; done
for dir in cli/internal/webui/dist cli/internal/labui/dist cli/cmd/f10eval/page; do
  mkdir -p "$dir"
  echo '*' >"$dir/.gitignore"
done
page=cli/internal/webui/dist/app/index.html

with="$tmp/bin:$tmp/tools"
without="$tmp/tools"

# run prints the exit code and how many builds ran: "0 5" is a whole build, "0 0" is none
run() {
  local path="$1" rc=0
  shift
  : >"$tmp/calls"
  PATH="$path" scripts/build-web.sh "$@" >"$tmp/out" 2>&1 || rc=$?
  echo "$rc $(grep -c '^web/' "$tmp/calls" || true)"
}

failed=0
check() {
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: got '$2', want '$3'"
    sed 's/^/     /' "$tmp/out"
    failed=1
  fi
}

check "no npm and no pages" "$(run "$without")" "3 0"
check "a first run builds" "$(run "$with")" "0 5"
check "it runs no install script" "$(grep -c 'npm .*ci --ignore-scripts' "$tmp/calls")" 1
check "a second run does not" "$(run "$with")" "0 0"
check "a current build needs no npm" "$(run "$without")" "0 0"
check "--force builds" "$(run "$with" --force)" "0 5"

echo two >ts/web/src/app.ts
check "no npm and old pages" "$(run "$without")" "4 0"
check "a changed source builds" "$(run "$with")" "0 5"
check "the page is the new one" "$(cat "$page")" two
echo x >ts/web/src/new.ts
check "an added source builds" "$(run "$with")" "0 5"
rm ts/web/src/new.ts
check "a deleted source builds" "$(run "$with")" "0 5"
echo more >>docs/design-system/README.md
check "a changed design text builds" "$(run "$with")" "0 5"
echo more >>ts/gen/api.ts
check "changed generated code builds" "$(run "$with")" "0 5"

touch "$tmp/mark"
mkdir -p ts/web/node_modules/.vite
echo cache >ts/web/node_modules/.vite/results.json
touch -t 203801010000 ts/web/node_modules/.vite/results.json
check "a test runner's cache does not build" "$(run "$with")" "0 0"
check "nor is it a newer source" "$(run "$with" --newer "$tmp/mark")" "1 0"
touch -t 203801010000 ts/web/src/app.ts
check "a newer source is" "$(run "$with" --newer "$tmp/mark")" "0 0"

rm cli/cmd/f10eval/page/app/page.css
check "a missing page builds" "$(run "$with")" "0 5"
mkdir cli/internal/webui/dist/assets
check "what an old build left is swept" "$(run "$with") $(ls cli/internal/webui/dist)" "0 0 app"

echo three >ts/web/src/app.ts
touch "$tmp/broken"
check "a failed build fails" "$(run "$with")" "1 1"
check "and keeps the pages" "$(cat "$page")" two
rm "$tmp/broken"
check "the next run tries again" "$(run "$with") $(cat "$page")" "0 5 three"

echo four >ts/web/src/app.ts
touch "$tmp/slow"
: >"$tmp/calls"
PATH="$with" scripts/build-web.sh >"$tmp/out" 2>&1 &
first=$!
PATH="$with" scripts/build-web.sh >>"$tmp/out" 2>&1
wait "$first"
check "two at once build once" "$(grep -c '^web/' "$tmp/calls") $(cat "$page")" "5 four"
rm "$tmp/slow"

# a pid no process has: one that ran and was reaped
true &
gone=$!
wait "$gone"
ln -s "$gone" ts/.web-lock
echo five >ts/web/src/app.ts
check "a lock whose owner is gone is taken" "$(run "$with") $(cat "$page")" "0 5 five"

echo six >ts/web/src/app.ts
ln -s "$gone" ts/.web-lock
touch "$tmp/slow"
: >"$tmp/calls"
runs=()
for _ in 1 2 3 4 5 6; do
  PATH="$with" scripts/build-web.sh >>"$tmp/out" 2>&1 &
  runs+=("$!")
done
wait "${runs[@]}"
rm "$tmp/slow"
check "six at once on a dead lock build once" "$(grep -c '^web/' "$tmp/calls") $(cat "$page")" "5 six"

ln -s "$$" ts/.web-lock
echo seven >ts/web/src/app.ts
check "a lock that is never let go fails" "$(F10_WEB_LOCK_LIMIT=1 run "$with")" "1 0"
check "and names itself" "$(grep -c "process $$ still holds the build.*remove ts/.web-lock" "$tmp/out")" 1
rm ts/.web-lock
check "the build goes on without it" "$(run "$with")" "0 5"
check "nothing is left behind" "$(find ts -maxdepth 1 -name '.web-*')" "ts/.web-build"

exit "$failed"
