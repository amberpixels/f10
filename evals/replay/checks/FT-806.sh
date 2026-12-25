# shellcheck shell=bash disable=SC2154 # lib.sh sets the variables
# FT-806: a command that only reads a plan must not take over the session's task.
repo app $'tracker:\n  kind: files\n  id: AB-###'

plan() { # plan <id>: a live plan saved long before the session
  echo "# $1: a plan" >"$REPO/.f10/plans/$1.md"
  touch -t 202601010000 "$REPO/.f10/plans/$1.md"
}
plan AB-12
plan AB-11

typed audit audit ""
ran audit "cat $REPO/.f10/plans/AB-12.md" "# AB-12: a plan"
got=$(run_task audit)
check "an audit that reads a plan keeps no task" "status shows task '$got'" test -z "$got"

typed ship ship "AB-12 --driven"
ran ship "cat .f10/plans/AB-11.md" "# AB-11: a plan"
got=$(run_task ship)
check "a ship run that reads another plan keeps its task" "status shows task '$got', want AB-12" test "$got" = AB-12

# no id is typed, so only the write can name the task
typed write plan ""
command="cat > $REPO/.f10/plans/AB-13.md <<'EOF'
# AB-13: a plan
EOF"
will write "$command"
echo "# AB-13: a plan" >"$REPO/.f10/plans/AB-13.md"
ran write "$command" ""
got=$(run_task write)
check "a plan the run writes from the shell still counts" "status shows task '$got', want AB-13" test "$got" = AB-13

# Its file is newer than the run, but another task's agent wrote it.
typed busy ship "AB-12 --driven"
sleep 1.1
echo "# AB-14: a plan" >"$REPO/.f10/plans/AB-14.md"
ran busy "cat .f10/plans/AB-14.md" "# AB-14: a plan"
got=$(run_task busy)
check "reading a plan another agent just saved keeps the run's task" "status shows task '$got', want AB-12" test "$got" = AB-12
