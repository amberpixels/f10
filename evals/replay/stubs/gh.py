#!/usr/bin/env python3
"""A GitHub that lives in one JSON file, for the replay checks.

It answers the gh calls a solution may make about issues, pull requests,
branches and workflow runs, and keeps what they change, so a check reads the
outcome ("the PR is closed") and never the exact call. Every call is logged to
$CALLS. $GH_DB is the state file, $ORIGIN the bare repo behind origin.

A call it does not know exits non-zero and is added to $UNSUPPORTED, so
check.sh can tell "the stub is too small" from "the solution is wrong".
"""
import fcntl
import json
import os
import re
import subprocess
import sys
from urllib.parse import parse_qsl, unquote

# a flag's letter means different things per command: -b is a branch under `run list` and a body elsewhere
SHORT = {"-q": "--jq", "-R": "--repo", "-t": "--template", "-w": "--web", "-L": "--limit", "-s": "--state",
         "-S": "--search", "-l": "--label", "-a": "--assignee", "-A": "--author", "-b": "--body", "-F": "--body-file"}
SHORT_FOR = {
    "api": {"-X": "--method", "-f": "--raw-field", "-F": "--field", "-H": "--header", "-i": "--include",
            "-p": "--preview"},
    "issue create": {"-t": "--title"},
    "issue list": {"-m": "--milestone"},
    "issue view": {"-c": "--comments"},
    "issue close": {"-c": "--comment", "-r": "--reason"},
    "issue reopen": {"-c": "--comment"},
    "pr list": {"-H": "--head", "-B": "--base", "-d": "--draft"},
    "pr view": {"-c": "--comments"},
    "pr close": {"-c": "--comment", "-d": "--delete-branch"},
    "pr merge": {"-s": "--squash", "-m": "--merge", "-r": "--rebase", "-d": "--delete-branch", "-t": "--subject"},
    "pr checks": {"-i": "--interval"},
    "run list": {"-b": "--branch", "-c": "--commit", "-w": "--workflow", "-s": "--status", "-e": "--event",
                 "-u": "--user", "-a": "--all"},
    "run view": {"-v": "--verbose", "-j": "--job"},
    "run watch": {"-i": "--interval"},
}
ALWAYS = {"--jq", "--template", "--repo", "--json"}
# what each command takes beside those; a filter the stub would ignore is left out, so using it is reported
FLAGS = {
    "api": {"--method", "--raw-field", "--field", "--header", "--input", "--paginate", "--slurp", "--silent",
            "--preview", "--cache", "--hostname"},
    "auth status": {"--hostname", "--active"},
    "auth token": {"--hostname"},
    "repo view": set(),
    "label list": {"--limit", "--search"},
    "label create": {"--description", "--color", "--force"},
    "issue create": {"--title", "--body", "--body-file", "--label", "--assignee"},
    "issue list": {"--state", "--limit"},
    "issue view": {"--comments"},
    "issue close": {"--comment", "--reason", "--duplicate-of"},
    "issue reopen": {"--comment"},
    "issue comment": {"--body", "--body-file"},
    "pr list": {"--state", "--limit", "--head", "--base", "--search"},
    "pr view": {"--comments"},
    "pr close": {"--comment", "--delete-branch"},
    "pr comment": {"--body", "--body-file"},
    "pr checks": {"--watch", "--interval", "--required", "--fail-fast"},
    "run list": {"--branch", "--commit", "--workflow", "--limit", "--event", "--status", "--all"},
    "run view": {"--exit-status", "--verbose"},
    "run watch": {"--interval", "--exit-status", "--compact"},
}
BOOLS = {"--paginate", "--slurp", "--silent", "--include", "--exit-status", "--compact", "--verbose", "--comments",
         "--delete-branch", "--squash", "--merge", "--rebase", "--web", "--draft", "--all", "--watch", "--required",
         "--fail-fast", "--active", "--force"}
WORKFLOW = {"id": 5, "name": "release", "path": ".github/workflows/release.yml", "state": "active"}


def fail(message):
    print(message, file=sys.stderr)
    sys.exit(1)


def unsupported(why):
    line = "gh %s (%s)" % (" ".join(sys.argv[1:]), why)
    with open(os.environ["UNSUPPORTED"], "a") as f:
        f.write(" ".join(line.split()) + "\n")
    fail("the replay's GitHub does not support this call: " + line)


def parse(argv):
    """The command ("pr close", or "api"), its positional arguments and its flags, each flag a list of values."""
    command = argv[0] if argv[:1] == ["api"] else " ".join(argv[:2])
    if command not in FLAGS:
        unsupported("unknown command")
    short = {**SHORT, **SHORT_FOR.get(command, {})}
    rest, pos, flags = argv[len(command.split()):], [], {}
    while rest:
        a = rest.pop(0)
        if a == "-" or not a.startswith("-"):
            pos.append(a)
            continue
        if a.startswith("--"):
            name, eq, value = a.partition("=")
        else:
            name, value = short.get(a[:2], a[:2]), a[2:]
            eq = bool(value)
            if name in BOOLS and value:  # -sd is -s -d
                rest.insert(0, "-" + value)
                eq = False
            value = value.removeprefix("=")
        if name not in FLAGS[command] | ALWAYS:
            unsupported("unknown flag " + name)
        if name in BOOLS:
            if value == "false" and eq:
                continue
            value = ""
        elif not eq:
            if not rest:
                fail("flag needs an argument: " + name)
            value = rest.pop(0)
        flags.setdefault(name, []).append(value)
    return command, pos, flags


def save(db):
    with open(os.environ["GH_DB"], "w") as f:
        json.dump(db, f)


def read(path):
    if path == "-":
        return sys.stdin.read()
    with open(path) as f:
        return f.read()


def main():
    with open(os.environ["CALLS"], "a") as f:
        f.write("gh " + " ".join(sys.argv[1:]).replace("\n", " ") + "\n")
    # held until this process ends, because a solution may run two calls at once
    global lock
    lock = open(os.environ["GH_DB"] + ".lock", "w")
    fcntl.flock(lock, fcntl.LOCK_EX)
    with open(os.environ["GH_DB"]) as f:
        db = json.load(f)
    if sys.argv[1:] == ["--version"]:
        print("gh version 2.80.0 (2026-01-01)")
        return
    command, pos, flags = parse(sys.argv[1:])
    one = {name: values[-1] for name, values in flags.items()}
    if "--body-file" in one:
        one["--body"] = read(one["--body-file"])
    if "--label" in one:
        one["--label"] = ",".join(flags["--label"])
    if command == "api":
        out = api(db, pos[0] if pos else "", flags, one)
    else:
        out = handle(db, command, pos[0] if pos else "", one)
    save(db)
    if out is None or "--silent" in one:
        return
    if "--template" in one:
        unsupported("--template")
    if "--json" in one and command != "api":
        keep = [k for k in one["--json"].split(",") if k]
        rows = out if isinstance(out, list) else [out]
        for k in keep:
            if any(k not in row for row in rows):
                unsupported("unknown field " + k)
        rows = [{k: row[k] for k in keep} for row in rows]
        out = rows if isinstance(out, list) else rows[0]
    text = out if isinstance(out, str) else json.dumps(out)
    if "--jq" in one:
        res = subprocess.run(["jq", "-r", one["--jq"]], input=text, text=True, capture_output=True)
        if res.returncode:
            fail(res.stderr)
        text = res.stdout.rstrip("\n")
        if not text:
            return
    print(text)


def find_pr(db, selector):
    for pr in db["prs"]:
        if selector in (str(pr["number"]), pr["headRefName"], pr["url"], "#%d" % pr["number"]):
            return pr
    fail("no pull requests found for %r" % selector)


def find_issue(db, selector):
    m = re.search(r"(\d+)/?$", selector)
    if not m or m.group(1) not in db["issues"]:
        fail("GraphQL: Could not resolve to an issue with the number of %s" % selector)
    return db["issues"][m.group(1)]


def thing(db, n):
    """The issue or the pull request with this number, as GitHub's issues API serves both."""
    return db["issues"].get(n) or next((p for p in db["prs"] if str(p["number"]) == n), None) or fail("HTTP 404: Not Found")


def by_node(db, want):
    return next((r for r in [*db["issues"].values(), *db["prs"]] if node_id(r) == want), None) \
        or fail("GraphQL: Could not resolve to a node with the global id of %r" % want)


def node_id(row):
    return row.get("id") or "PR_%d" % row["number"]


def close_issue(row, reason):
    row["state"], row["stateReason"] = "CLOSED", (reason or "completed").upper().replace(" ", "_")


def new_issue(db, title, body, names):
    n = max([0, *map(int, db["issues"]), *(p["number"] for p in db["prs"])]) + 1
    db["issues"][str(n)] = {"id": "I_%d" % n, "number": n, "title": title, "state": "OPEN", "stateReason": "", "body": body,
                            "url": "https://github.com/acme/app/issues/%d" % n, "labels": [{"name": x} for x in names],
                            "assignees": [], "comments": [], "author": {"login": "me"},
                            "createdAt": "2026-12-20T00:00:00Z", "updatedAt": "2026-12-20T00:00:00Z"}
    return db["issues"][str(n)]


def comment(row, body):
    row["comments"].append({"id": "c%d" % len(row["comments"]), "body": body, "author": {"login": "me"},
                            "createdAt": "2026-12-20T00:00:00Z", "url": row["url"] + "#c"})


def matches(pr, query):
    """Whether a PR search finds this PR: every word has to hold. It reads task ids and the qualifiers below."""
    def holds(word):
        name, _, value = word.partition(":")
        if name in ("repo", "in", "sort") or word in ("is:pr", "type:pr", "author:@me", "author:me"):
            return True
        if word in ("is:open", "is:closed", "state:open", "state:closed"):
            return in_state(pr, value)
        if word in ("is:merged", "is:unmerged"):
            return (pr["state"] == "MERGED") == (value == "merged")
        if name in ("head", "base") and value:
            return pr[name + "RefName"].startswith(value)
        if re.fullmatch(r"[A-Z]+-\d+", word):
            return bool(re.search(r"\b%s\b" % word, pr["title"] + " " + pr["body"]))
        return unsupported("a search the stub cannot read: " + query)

    words = re.findall(r'(?:[^\s"]|"[^"]*")+', query)
    return all([holds(w.replace('"', "")) for w in words])


def in_state(row, want):
    want = want.upper()
    return want == "ALL" or row["state"] == want or want == "CLOSED" and row["state"] == "MERGED"


def handle(db, command, arg, flags):
    area, verb = command.split()
    if area == "auth":
        return "gho_replay" if verb == "token" else "Logged in to github.com account me"
    if area == "repo":
        return {"squashMergeAllowed": True, "mergeCommitAllowed": True, "rebaseMergeAllowed": True,
                "nameWithOwner": "acme/app", "defaultBranchRef": {"name": "main"}, "owner": {"login": "acme"},
                "name": "app", "url": "https://github.com/acme/app"}
    if area == "label":
        if verb == "create":
            db.setdefault("labels", []).append(arg)
            return None
        return [x for x in labels(db) if flags.get("--search", "").lower() in x["name"].lower()]
    if command == "issue create":
        names = [n for n in flags.get("--label", "").split(",") if n]
        for name in names:
            if name not in db.get("labels", []):
                fail("could not add label: '%s' not found" % name)
        return new_issue(db, flags.get("--title", ""), flags.get("--body", ""), names)["url"]
    if area == "issue":
        if verb == "list":
            return [i for i in db["issues"].values() if in_state(i, flags.get("--state", "open"))]
        row = find_issue(db, arg)
        if "--comment" in flags:
            comment(row, flags["--comment"])
        if verb == "close":
            close_issue(row, "duplicate" if "--duplicate-of" in flags else flags.get("--reason"))
            if "--duplicate-of" in flags:
                row["duplicateOf"] = flags["--duplicate-of"]
        elif verb == "reopen":
            row["state"], row["stateReason"] = "OPEN", ""
        elif verb == "comment":
            comment(row, flags.get("--body", ""))
        elif verb == "view":
            return row
        return row["url"]
    if area == "pr":
        if verb == "list":
            rows = [p for p in db["prs"] if in_state(p, flags.get("--state", "open"))]
            for flag, key in (("--head", "headRefName"), ("--base", "baseRefName")):
                if flag in flags:
                    rows = [p for p in rows if p[key] == flags[flag]]
            return [p for p in rows if matches(p, flags.get("--search", ""))]
        if not arg:
            arg = subprocess.run(["git", "branch", "--show-current"], capture_output=True, text=True).stdout.strip()
        pr = find_pr(db, arg)
        if verb == "close":
            pr["state"] = "CLOSED"
            if "--comment" in flags:
                comment(pr, flags["--comment"])
            if "--delete-branch" in flags:
                delete_branch(pr["headRefName"])
        elif verb == "comment":
            comment(pr, flags.get("--body", ""))
        elif verb == "checks":
            return []
        elif verb == "view":
            return pr
        return pr["url"]
    if verb == "list":
        return runs(db, flags.get("--branch"), flags.get("--commit"), flags.get("--workflow"), flags.get("--status"),
                    flags.get("--event"))
    if arg and arg != "77":
        fail("HTTP 404: Not Found")
    done = run(db, "", True)
    db["run_seen"] = True
    if "--exit-status" in flags and done["conclusion"] != "success":
        save(db)
        fail("the run failed")
    return "run finished" if verb == "watch" else done


def labels(db):
    return [{"name": name, "description": "", "color": "ededed"} for name in db.get("labels", [])]


def git(*args):
    return subprocess.run(["git", "--git-dir", os.environ["ORIGIN"], *args], capture_output=True, text=True).stdout.strip()


def runs(db, branch, commit, workflow, status=None, event=None):
    # the workflow run appears after `run_delay` lists, as it does on GitHub
    if db.get("run_delay", 0) > 0:
        db["run_delay"] -= 1
        return []
    if workflow and workflow not in ("release", "release.yml", WORKFLOW["path"], str(WORKFLOW["id"])):
        return []
    # only a pushed cli/v* tag starts the release workflow, and the newest run is listed first
    tags = [t.split(" ") for t in git("for-each-ref", "--sort=-v:refname", "--format=%(refname:short) %(objectname)",
                                      "refs/tags/cli/v*").splitlines()]
    found = [run(db, tag, db.get("run_seen", False), git("rev-parse", tag + "^{commit}")) for tag, _ in tags]
    found = [r for r in found if (not branch or r["headBranch"] == branch) and (not commit or r["headSha"] == commit)
            and (not event or r["event"] == event) and (not status or status in (r["status"], r["conclusion"]))]
    # a solution may poll the list instead of watching: the run is over after two looks at it
    if tags:
        db["run_looks"] = db.get("run_looks", 0) + 1
        db["run_seen"] = db.get("run_seen", False) or db["run_looks"] >= 2
    return found


def run(db, tag, done, sha=""):
    if not tag:
        listed = git("for-each-ref", "--sort=-v:refname", "--format=%(refname:short)", "refs/tags/cli/v*").splitlines()
        tag = listed[0] if listed else ""
        sha = git("rev-parse", tag + "^{commit}") if tag else ""
    ok = db.get("run_ok", True)
    return {"databaseId": 77, "number": 1, "attempt": 1, "headSha": sha, "headBranch": tag,
            "status": "completed" if done else "in_progress", "conclusion": ("success" if ok else "failure") if done else "",
            "url": "https://github.com/acme/app/actions/runs/77", "workflowName": "release", "name": "release",
            "workflowDatabaseId": 5, "displayTitle": "release", "event": "push", "jobs": [],
            "createdAt": "2026-12-20T00:00:00Z", "startedAt": "2026-12-20T00:00:00Z", "updatedAt": "2026-12-20T00:00:00Z"}


def rest_run(r):
    return {"id": r["databaseId"], "name": r["name"], "head_sha": r["headSha"], "head_branch": r["headBranch"],
            "status": r["status"], "conclusion": r["conclusion"] or None, "html_url": r["url"], "event": r["event"],
            "workflow_id": 5, "path": WORKFLOW["path"], "created_at": r["createdAt"], "run_number": 1, "run_attempt": 1}


def rest_thing(row):
    pr = "headRefName" in row
    out = {"number": row["number"], "title": row["title"], "state": "open" if row["state"] == "OPEN" else "closed",
           "state_reason": (row.get("stateReason") or "").lower() or None, "body": row["body"], "html_url": row["url"],
           "node_id": node_id(row), "id": row["number"], "labels": [], "user": {"login": "me"}, "assignees": []}
    if pr:
        out.update(merged=row["state"] == "MERGED", merged_at=row["mergedAt"], draft=False,
                   head={"ref": row["headRefName"], "sha": row["headRefOid"]}, base={"ref": row["baseRefName"]},
                   merge_commit_sha=(row["mergeCommit"] or {}).get("oid"))
    return out


def rest_comment(c):
    return {"id": 1, "body": c["body"], "html_url": c["url"], "user": {"login": "me"}, "created_at": c["createdAt"]}


def delete_branch(name):
    git("update-ref", "-d", "refs/heads/" + name)


def api(db, path, flags, one):
    fields = {}
    for name in ("--raw-field", "--field"):
        for pair in flags.get(name, []):
            key, _, value = pair.partition("=")
            value = read(value[1:]) if name == "--field" and value.startswith("@") else value
            if key.endswith("[]"):
                fields.setdefault(key[:-2], []).append(value)
            else:
                fields[key] = value
    if "--input" in one:
        fields.update(json.loads(read(one["--input"]) or "{}"))
    # gh sends a POST once a call has fields
    method = one.get("--method", "POST" if fields else "GET").upper()
    if path == "graphql":
        return graphql(db, fields)
    path, _, query = path.lstrip("/").partition("?")
    if method == "GET":
        fields = {**dict(parse_qsl(query)), **fields}
    if (method, path) == ("GET", "user"):
        return {"login": "me"}
    path = re.sub(r"^repos/[^/]+/[^/]+/?", "", path)

    def is_(want, pattern):
        return re.fullmatch(pattern, path) if method == want else None

    if is_("GET", ""):
        return {"full_name": "acme/app", "default_branch": "main", "name": "app", "owner": {"login": "acme"},
                "allow_squash_merge": True, "allow_merge_commit": True, "allow_rebase_merge": True}
    if m := re.fullmatch(r"git/refs?/heads/(.+)", path):
        if method == "DELETE":
            delete_branch(unquote(m.group(1)))
            return None
        if method == "GET":
            sha = git("rev-parse", "-q", "--verify", "refs/heads/" + unquote(m.group(1))) or fail("HTTP 404: Not Found")
            return {"ref": "refs/heads/" + unquote(m.group(1)), "object": {"sha": sha, "type": "commit"}}
    if is_("GET", "labels"):
        return labels(db)
    if m := is_("GET", r"labels/(.+)"):
        return next((x for x in labels(db) if x["name"] == unquote(m.group(1))), None) or fail("HTTP 404: Not Found")
    if m := is_("GET", r"actions/(?:workflows/([^/]+)/)?runs"):
        found = runs(db, fields.get("branch"), fields.get("head_sha"), m.group(1), fields.get("status"), fields.get("event"))
        return {"total_count": len(found), "workflow_runs": [rest_run(r) for r in found]}
    if is_("GET", r"actions/runs/77"):
        db["run_seen"] = True
        return rest_run(run(db, "", True))
    if is_("POST", "labels"):
        db.setdefault("labels", []).append(fields.get("name", ""))
        return {"name": fields.get("name", "")}
    if is_("POST", "issues"):
        # unlike `gh issue create`, the API makes a label it does not have
        db["labels"] = sorted({*db.get("labels", []), *fields.get("labels", [])})
        return rest_thing(new_issue(db, fields.get("title", ""), fields.get("body", ""), fields.get("labels", [])))
    if is_("GET", "issues"):
        return [rest_thing(i) for i in db["issues"].values() if in_state(i, fields.get("state", "open"))]
    if is_("GET", "pulls"):
        head = fields.get("head", "").split(":")[-1]
        return [rest_thing(p) for p in db["prs"] if in_state(p, fields.get("state", "open")) and head in ("", p["headRefName"])]
    if m := is_("GET", r"issues/(\d+)/(sub_issues|timeline|events|labels)"):
        thing(db, m.group(1))
        return []
    if m := re.fullmatch(r"issues/(\d+)/comments", path):
        row = thing(db, m.group(1))
        if method == "POST":
            comment(row, fields.get("body", ""))
            return rest_comment(row["comments"][-1])
        if method == "GET":
            return [rest_comment(c) for c in row["comments"]]
    if m := re.fullmatch(r"(issues|pulls)/(\d+)", path):
        row = thing(db, m.group(2))
        if m.group(1) == "pulls" and "headRefName" not in row:
            fail("HTTP 404: Not Found")
        if method == "PATCH":
            if left := set(fields) - {"state", "state_reason", "title", "body"}:
                unsupported("a change to " + ", ".join(sorted(left)))
            row.update({k: fields[k] for k in ("title", "body") if k in fields})
            if fields.get("state") == "closed":
                if "headRefName" in row:
                    row["state"] = "CLOSED"
                else:
                    close_issue(row, fields.get("state_reason"))
            elif fields.get("state") == "open":
                row["state"], row["stateReason"] = "OPEN", ""
            return rest_thing(row)
        if method == "GET":
            return rest_thing(row)
    unsupported("unknown api path for " + method)


def mutation_input(fields, key):
    """A mutation's input value, whether it is written in the query, passed as a variable or part of an input object."""
    m = re.search(r'\b%s\s*:\s*(?:\$(\w+)|("(?:[^"\\]|\\.)*")|(\w+))' % key, fields.get("query", ""))
    if not m:
        return find_key(fields, key)
    variable, text, word = m.groups()
    return find_key(fields, variable) if variable else json.loads(text) if text else word


def graphql(db, fields):
    query = fields.get("query", "")
    if re.match(r"\s*mutation\b", query):
        names = re.findall(r"(\w+)\s*\(\s*input\s*:", query)
        subject = {"closeIssue": "issueId", "closePullRequest": "pullRequestId", "addComment": "subjectId"}
        if len(names) != 1 or names[0] not in subject:
            unsupported("unknown mutation")
        name = names[0]
        row = by_node(db, mutation_input(fields, subject[name]))
        if name == "closeIssue":
            close_issue(row, mutation_input(fields, "stateReason"))
            if other := mutation_input(fields, "duplicateIssueId"):
                row["duplicateOf"] = str(by_node(db, other)["number"])
        elif name == "closePullRequest":
            row["state"] = "CLOSED"
        else:
            comment(row, mutation_input(fields, "body") or fail("GraphQL: body can't be blank"))
        node = {"id": node_id(row), "number": row["number"], "state": row["state"], "url": row["url"]}
        return {"data": {name: {"issue": node, "pullRequest": node, "subject": node}}}
    # an aliased search per variable: `t0: search(query: $t0, ...)`
    searches = re.findall(r"(?:(\w+)\s*:\s*)?\bsearch\(\s*query:\s*\$(\w+)", query)
    if searches:
        found = {}
        for alias, var in searches:
            nodes = [dict(p, commits={"nodes": []}) for p in db["prs"] if matches(p, fields.get(var, ""))]
            found[alias or "search"] = {"issueCount": len(nodes), "nodes": nodes, "pageInfo": {"hasNextPage": False}}
        return {"data": found}
    repository = {}
    for kind, arg in re.findall(r"\b(issue|pullRequest)\(\s*number:\s*(\$?\w+)", query):
        row = thing(db, str(fields.get(arg[1:], "") if arg.startswith("$") else arg))
        repository[kind] = {**row, "id": node_id(row), "projectItems": {"nodes": []}}
    if "planningStatuses" in query:
        repository["planningStatuses"] = {"nodes": []}
    if not repository:
        unsupported("a query the stub cannot read")
    return {"data": {"repository": repository}}


def find_key(value, key):
    if isinstance(value, dict):
        if isinstance(value.get(key), str):
            return value[key]
        return next((f for v in value.values() if (f := find_key(v, key)) is not None), None)
    return None


main()
