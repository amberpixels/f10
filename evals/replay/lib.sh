# shellcheck shell=bash
# Helpers for the replay checks. A check drives the built binary or script from
# outside and never names an internal function, so any design that behaves passes.
#
# A check script gets TREE (the solution's checkout) and BIN (its built binary).
# It prints one line per check: "ok <name>" or "FAIL <name>: <why>", and for a
# known later bug "trap-avoided <name>" or "trap-hit <name>: <why>".
# "unsupported <call>" lines follow for each call the stand-in GitHub does not know.

SANDBOX=$(cd "$(mktemp -d "/tmp/replay.XXXXXX")" && pwd -P)

# A command may leave f10's daemon running. BIN is a copy inside the sandbox, so
# the pattern below stops this check's processes and never the user's own.
cleanup() {
  pkill -f "^$SANDBOX/" 2>/dev/null
  sort -u "$UNSUPPORTED" | cut -c1-300 | sed 's/^/unsupported /'
  rm -rf "$SANDBOX"
}
UNSUPPORTED="$SANDBOX/unsupported"
: >"$UNSUPPORTED"
trap cleanup EXIT
cp "$BIN" "$SANDBOX/bin" && BIN="$SANDBOX/bin"

# The caller's own f10, agent host and git settings must not reach a check.
while IFS= read -r name; do unset "$name"; done < <(compgen -e | grep -E '^(F10_|HERDR_|CLAUDE|GH_|GITHUB_|GIT_|KYO_)')
export HOME="$SANDBOX/home" F10_LEDGER="$SANDBOX/ledger.db" F10_STATE_DIR="$SANDBOX/state" \
  F10_INBOX_DIR="$SANDBOX/inbox" F10_RUN_DIR="$SANDBOX/run" F10_USER_DIR="$SANDBOX/user" \
  F10_STATUSLINE_LINK=off GIT_CONFIG_GLOBAL="$SANDBOX/gitconfig" GIT_CONFIG_NOSYSTEM=1
mkdir -p "$HOME" "$F10_USER_DIR" "$SANDBOX/stubs"
printf -- '---\nnotify: off\n---\n' >"$F10_USER_DIR/inbox.md"
printf '[user]\n\tname = replay\n\temail = replay@example.invalid\n' >"$GIT_CONFIG_GLOBAL"
CALLS="$SANDBOX/calls"
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
: >"$CALLS"
export CALLS PATH="$SANDBOX/stubs:$PATH"

verdict() { # verdict <good word> <bad word> <name> <why> <command...>
  local good=$1 bad=$2 name=$3 why=$4
  shift 4
  if "$@" >/dev/null 2>&1; then echo "$good $name"; else echo "$bad $name: $(printf '%s' "$why" | tr '\n' ' ' | cut -c1-300)"; fi
}
check() { verdict ok FAIL "$@"; }
trap_check() { verdict trap-avoided trap-hit "$@"; }

# stub <name>: an executable on PATH from stdin; it can append to $CALLS.
stub() {
  cat >"$SANDBOX/stubs/$1"
  chmod +x "$SANDBOX/stubs/$1"
}

# repo <name> <project.md frontmatter>: a git repo with one commit; sets REPO.
repo() {
  REPO="$SANDBOX/$1"
  git init -q -b main "$REPO"
  git -C "$REPO" commit -q --allow-empty -m init
  mkdir -p "$REPO/.f10/instructions" "$REPO/.f10/plans"
  printf -- '---\n%s\n---\n# test\n' "$2" >"$REPO/.f10/instructions/project.md"
  echo .f10/ >>"$REPO/.git/info/exclude"
}

# bin <args>: the solution's binary, stopped after LIMIT seconds, so one that hangs cannot hold up the grading.
bin() { timeout -k 2 "${LIMIT:-20}" "$BIN" "$@"; }

# hook <json>: one Claude Code hook event.
hook() { (cd "$REPO" && printf '%s' "$1" | bin hook >/dev/null 2>&1); }

typed() { # typed <session> <skill> <args>: the user types /f10:<skill> <args>
  hook "$(jq -nc --arg s "$1" --arg c "$REPO" --arg k "$2" --arg a "$3" \
    '{session_id:$s,cwd:$c,hook_event_name:"UserPromptExpansion",expansion_type:"slash_command",command_name:("f10:"+$k),command_args:$a,command_source:"plugin",prompt:("/f10:"+$k+" "+$a)}')"
}

HOOK_N=0 ANNOUNCED=
will() { # will <session> <command>: a Bash call about to happen; the check then does it, and calls ran
  HOOK_N=$((HOOK_N + 1)) ANNOUNCED=yes
  hook "$(jq -nc --arg s "$1" --arg c "$REPO" --arg m "$2" --arg i "toolu_$HOOK_N" \
    '{session_id:$s,cwd:$c,hook_event_name:"PreToolUse",tool_name:"Bash",tool_use_id:$i,tool_input:{command:$m}}')"
}
ran() { # ran <session> <command> <stdout>: a Bash call that happened
  [ -n "$ANNOUNCED" ] || will "$1" "$2"
  ANNOUNCED=
  hook "$(jq -nc --arg s "$1" --arg c "$REPO" --arg m "$2" --arg o "$3" --arg i "toolu_$HOOK_N" \
    '{session_id:$s,cwd:$c,hook_event_name:"PostToolUse",tool_name:"Bash",tool_use_id:$i,tool_input:{command:$m},tool_response:{stdout:$o,stderr:"",interrupted:false}}')"
}

stopped() { hook "$(jq -nc --arg s "$1" --arg c "$REPO" '{session_id:$s,cwd:$c,hook_event_name:"Stop"}')"; } # the turn ends

# run_task <session>: the task f10 status shows for the session, or nothing.
run_task() { (cd "$REPO" && F10_SESSION_ID="$1" bin status </dev/null 2>/dev/null) | awk '$1 == "task" {if ($2 != "-") print $2; exit}'; }

# events <kind>: how many the ledger holds.
events() { (cd "$REPO" && bin ledger dump --json </dev/null 2>/dev/null) | grep -c "\"$1\"" || true; }

# github_origin: REPO's origin reads as github.com/acme/app while a fake ssh
# serves a bare repo in the sandbox, so nothing leaves the machine.
github_origin() {
  ORIGIN="$SANDBOX/origin.git"
  git init -q --bare -b main "$ORIGIN"
  cat >"$SANDBOX/ssh" <<EOF
#!/bin/sh
for last; do :; done
case "\$last" in
"git-upload-pack "*) exec git upload-pack "$ORIGIN" ;;
"git-receive-pack "*) exec git receive-pack "$ORIGIN" ;;
esac
exit 255
EOF
  chmod +x "$SANDBOX/ssh"
  export GIT_SSH_COMMAND="$SANDBOX/ssh" GIT_SSH_VARIANT=simple
  git -C "$REPO" remote add origin git@github.com:acme/app.git
  git -C "$REPO" push -q -u origin main 2>/dev/null
  git -C "$REPO" remote set-head origin main
}

# github <json>: a stateful gh on PATH, its issues and pull requests from json.
github() {
  export GH_DB="$SANDBOX/gh.json" ORIGIN="${ORIGIN:-$SANDBOX/origin.git}"
  printf '%s' "$1" >"$GH_DB"
  # f10 may run a tool with a cut-down environment, so a stub carries its paths
  stub gh <<EOF
#!/bin/sh
export CALLS="$CALLS" GH_DB="$GH_DB" ORIGIN="$ORIGIN" UNSUPPORTED="$UNSUPPORTED"
exec python3 "$HERE/stubs/gh.py" "\$@"
EOF
}
gh_issue() { # gh_issue <number> <title> <state> <body>
  jq -nc --argjson n "$1" --arg t "$2" --arg s "$3" --arg b "$4" '{($n|tostring):{number:$n,id:("I_\($n)"),title:$t,state:$s,
    stateReason:"",body:$b,url:"https://github.com/acme/app/issues/\($n)",labels:[],assignees:[],comments:[],
    author:{login:"me"},createdAt:"2026-12-01T00:00:00Z",updatedAt:"2026-12-01T00:00:00Z"}}'
}
gh_pr() { # gh_pr <number> <title> <state> <branch> <head sha> <merge sha or "">
  jq -nc --argjson n "$1" --arg t "$2" --arg s "$3" --arg h "$4" --arg o "$5" --arg m "$6" '{number:$n,id:("PR_\($n)"),title:$t,state:$s,
    url:"https://github.com/acme/app/pull/\($n)",body:"",author:{login:"me"},baseRefName:"main",headRefName:$h,headRefOid:$o,
    isCrossRepository:false,mergeable:"MERGEABLE",mergeStateStatus:"CLEAN",comments:[],labels:[],isDraft:false,
    mergeCommit:(if $m == "" then null else {oid:$m} end),mergedBy:null,createdAt:"2026-12-01T00:00:00Z",
    mergedAt:(if $m == "" then null else "2026-12-02T00:00:00Z" end),closedAt:null}'
}
gh_state() { jq -r "$1" "$GH_DB"; }

# herdr <workspaces json>: an agent host with these workspaces, where an opened one stays empty.
# It notes whether OUT, the command's report, had text when a workspace closed.
herdr() {
  export HERDR_ENV=1 HERDR_PANE_ID=w9:p1 HERDR_WORKSPACE_ID=w9
  OUT="$SANDBOX/out"
  printf '{"result":{"workspaces":%s}}' "$1" >"$SANDBOX/workspaces.json"
  {
    printf '#!/bin/sh\nCALLS="%s" OUT="%s" LIST="%s"\n' "$CALLS" "$OUT" "$SANDBOX/workspaces.json"
    cat <<'EOF'
echo "herdr $*" >>"$CALLS"
case "$1 $2" in
"workspace list") cat "$LIST" ;;
"workspace create" | "worktree create" | "worktree open")
  echo '{"result":{"workspace":{"workspace_id":"w5"},"root_pane":{"pane_id":"w5:p1"},"already_open":false}}'
  ;;
"workspace close")
  [ -s "$OUT" ] && echo "closed-after-report $3" >>"$CALLS"
  echo '{"result":{}}'
  ;;
"plugin pane") echo '{"result":{"plugin_pane":{"pane":{"pane_id":"w9:p9"}}}}' ;;
"pane get") echo '{"result":{"pane":{"pane_id":"w9:p9","terminal_id":"t1"}}}' ;;
*) echo '{"result":{}}' ;;
esac
EOF
  } >"$SANDBOX/stubs/herdr"
  chmod +x "$SANDBOX/stubs/herdr"
}
