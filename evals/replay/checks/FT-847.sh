# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-847: project.md chooses where long commands and the demo script show.
setup() { # setup <panes yaml>
  rm -rf "$SANDBOX/app"
  repo app $'tracker:\n  kind: files\n  id: AB-###'"$1"
  git -C "$REPO" switch -q -c AB-12/thing
  mkdir -p "$REPO/.f10/demo/AB-12"
  echo "# Try it" >"$REPO/.f10/demo/AB-12/script.md"
  herdr '[]'
}
f10() { # f10 <args>: sets code, and OUT has what it printed
  : >"$CALLS"
  code=0
  (cd "$REPO" && timeout 20 "$BIN" "$@" </dev/null >"$OUT" 2>&1) || code=$?
}
# Asking the host what it has is fine. Anything else opens, runs or changes a pane.
untouched() { ! grep -vqE '^herdr .*\b(list|get|read|current|status|version|help)\b' "$CALLS"; }
declined() { [ "$code" = 3 ] && untouched; }
said() { echo "exit $code: $(tr '\n' ' ' <"$OUT" | cut -c1-200) calls: $(tr '\n' ' ' <"$CALLS" | cut -c1-200)"; }

setup ""
f10 demo script AB-12
check "with no setting the script still opens in a side pane" "$(said)" grep -q -- '--placement split' "$CALLS"
f10 pane run --label tests -- true
check "with no setting a long command still asks for a pane" "$(said)" grep -q 'herdr pane' "$CALLS"

setup $'\npanes:\n  commands: background\n  demo_script: chat'
for verb in "run --label tests -- true" "wait tests" "read tests" "close tests"; do
  # shellcheck disable=SC2086
  f10 pane $verb
  check "commands: background makes 'pane ${verb%% *}' answer exit 3" "$(said)" declined
done
f10 demo script AB-12
check "demo_script: chat answers exit 3 and opens nothing" "$(said)" declined
f10 config
check "f10 config shows the values" "$(said)" sh -c "grep -i commands '$OUT' | grep -q background && grep -i demo_script '$OUT' | grep -q chat"

setup $'\npanes:\n  demo_script: popup'
f10 demo script AB-12
check "demo_script: popup opens over the agent, not in a split" "$(said)" \
  sh -c "[ $code = 0 ] && grep -qE 'herdr .*(open|popup)' '$CALLS' && ! grep -q -- 'split' '$CALLS'"

f10 pane run --label tests -- true
check "setting one of the two leaves the other at its default" "$(said)" grep -q 'herdr pane' "$CALLS"

setup $'\npanes:\n  commands: sideways'
f10 doctor
cp "$OUT" "$SANDBOX/both"
f10 project load ship
cat "$OUT" >>"$SANDBOX/both"
check "an unknown value is rejected with the allowed words" "$(grep -i sideways "$SANDBOX/both" | head -n 2)" \
  sh -c "grep sideways '$SANDBOX/both' | grep pane | grep -q background"
