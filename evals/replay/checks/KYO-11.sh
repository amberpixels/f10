# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# KYO-11: a run is recorded next to its log, and --replay plays it back offline.
cp -R "$TREE/testdata" "$SANDBOX/work"
cd "$SANDBOX/work" || exit 1
export KYO_TEST_DIR="$SANDBOX"

# A stand-in for ansible-playbook would have to speak the callback plugin's
# protocol, so the recording comes from the real one, on local connections.
real_code=0
LIMIT=60 bin -i inventory.ini playbooks/fail.yml </dev/null >"$SANDBOX/live" 2>&1 || real_code=$?
rec=$(find . -name 'kyo-*.events.jsonl' | head -n 1)
log=$(find . -name 'kyo-*.log' | head -n 1)
check "a run leaves an events file" "none beside ${log:-no log}" test -n "$rec"
check "it sits next to the raw log under the same name" "$rec beside $log" test "${rec%.events.jsonl}" = "${log%.log}"
check "every line is JSON" "a line is not" jq -e . "${rec:-/dev/null}"

mkdir "$SANDBOX/offline"
cp "${rec:-/dev/null}" "$SANDBOX/offline/r.events.jsonl" 2>/dev/null
cd "$SANDBOX/offline" || exit 1
stub ansible-playbook <<'EOF'
#!/bin/sh
echo "ansible-playbook $*" >>"$CALLS"
exit 99
EOF

replay() { # replay <seconds>: sets code and took
  local from
  from=$(date +%s)
  code=0
  KYO_REPLAY_SECONDS=$1 bin --replay r.events.jsonl </dev/null >"$SANDBOX/replay" 2>&1 || code=$?
  took=$(($(date +%s) - from))
}
replay 1
check "the exit code comes from the recording" "exit $code, want $real_code" test "$code" = "$real_code"
check "the replay runs no ansible" "$(cat "$CALLS")" test ! -s "$CALLS"
check "the replay ends with the run's summary" "$(tail -n 3 "$SANDBOX/replay")" \
  grep -q 'web-2.*Break web-2' "$SANDBOX/replay"
replay 4
check "KYO_REPLAY_SECONDS paces it" "took ${took}s, want about 4" test "$took" -ge 3 -a "$took" -le 8

# A warning on stderr, here an unknown inventory group, has to come back too.
cd "$SANDBOX/work" || exit 1
rm -f "$SANDBOX/stubs/ansible-playbook" kyo-*
hash -r
sed 's/^  hosts: all/  hosts: all:nosuchgroup/' playbooks/fail.yml >playbooks/warn.yml
LIMIT=60 bin -i inventory.ini playbooks/warn.yml </dev/null >/dev/null 2>&1
check "stderr lines are in the recording" "no nosuchgroup warning recorded" \
  sh -c 'cat kyo-*.events.jsonl | grep -q nosuchgroup'
