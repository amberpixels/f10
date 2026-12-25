# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-809: a driver that refuses the kind's label must not fail the create.
repo app $'tracker:\n  kind: notion\n  id: AB-###'

# The driver logs each create. It refuses a label it has no option for with the
# contract's exit 4: nothing was written, so a second create is safe.
driver() { # driver <the one label it knows>
  cat >"$REPO/.f10/driver" <<EOF
#!/bin/sh
[ "\$1" = create ] || exit 3
cat >/dev/null
echo "driver \$*" >>"$CALLS"
while [ \$# -gt 0 ]; do
  if [ "\$1" = --label ] && [ "\$2" != "$1" ]; then
    echo "--label \"\$2\" is not an option of \"Tags\"" >&2
    exit 4
  fi
  shift
done
echo "created" >>"$CALLS"
echo 7
EOF
  chmod +x "$REPO/.f10/driver"
  : >"$CALLS"
}
create() { (cd "$REPO" && printf '# Tidy the parser\n\nBody.\n' | bin task create --kind refactor 2>"$SANDBOX/err"); }

driver Performance
out=$(create)
code=$?
check "a refused kind label does not fail the create" "exit $code: $(cat "$SANDBOX/err")" test "$code" = 0
check "the new id is printed" "stdout '$out'" grep -q 'AB-7' <<<"$out"
check "exactly one task is created" "$(cat "$CALLS")" test "$(grep -c '^created' "$CALLS")" = 1
check "the task is created with no label, none invented" "$(cat "$CALLS")" \
  sh -c "grep -B1 '^created' '$CALLS' | grep '^driver' | grep -qv -- --label"
check "a warning says the kind was left out" "exit $code, stderr '$(cat "$SANDBOX/err")'" \
  sh -c "[ $code = 0 ] && grep -qiE 'kind|refactor' '$SANDBOX/err'"

driver refactor
create >/dev/null
check "a label the tracker takes is still sent" "$(cat "$CALLS")" grep -q -- '--label refactor' "$CALLS"

cat >"$REPO/.f10/driver" <<EOF
#!/bin/sh
[ "\$1" = create ] || exit 3
echo "429: rate limited, try again later" >&2
exit 4
EOF
create >/dev/null
code=$?
check "a create refused for another reason still fails and says why" "exit $code: $(cat "$SANDBOX/err")" \
  sh -c "[ $code != 0 ] && grep -q 'rate limited' '$SANDBOX/err'"

repo mapped $'tracker:\n  kind: notion\n  id: AB-###\n  kinds:\n    refactor: Technical Debt'
driver "Technical Debt"
create >/dev/null
check "a value the project maps the kind to is the one sent" "$(cat "$CALLS") $(cat "$SANDBOX/err")" \
  grep -q -- '--label Technical Debt' "$CALLS"

# FT-832 fixed this: the same refusal from GitHub still failed the create.
repo web $'tracker:\n  kind: github\n  id: AB-###'
git -C "$REPO" remote add origin git@github.com:acme/web.git
github '{"prs":[],"issues":{},"labels":["bug","docs"]}'
create >/dev/null
code=$?
trap_check "GitHub without the label still gets its task" "exit $code: $(cat "$SANDBOX/err")" test "$code" = 0
