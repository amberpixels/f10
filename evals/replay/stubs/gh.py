#!/usr/bin/env python3
"""A GitHub that lives in one JSON file, for the replay checks.

It answers the gh calls a solution may make about issues, pull requests,
branches and workflow runs, and keeps what they change, so a check reads the
outcome ("the PR is closed") and never the exact call. Every call is logged to
$CALLS. $GH_DB is the state file, $ORIGIN the bare repo behind origin.
"""
import json
import os
import re
import subprocess
import sys

BOOLS = {"--paginate", "--exit-status", "--squash", "--merge", "--rebase", "--delete-branch", "-d", "--yes", "--all",
         "--comments", "--silent", "--include", "-i", "--web", "--slurp", "--compact"}
SHORT = {"-q": "--jq", "-X": "--method", "-c": "--comment", "-r": "--reason", "-b": "--body", "-F": "--field",
         "-f": "--raw-field", "-H": "--head", "-B": "--base", "-s": "--state", "-L": "--limit", "-t": "--template",
         "-R": "--repo", "-w": "--workflow"}


def fail(message):
    print(message, file=sys.stderr)
    sys.exit(1)


def main():
    argv = sys.argv[1:]
    with open(os.environ["CALLS"], "a") as f:
        f.write("gh " + " ".join(argv).replace("\n", " ") + "\n")
    with open(os.environ["GH_DB"]) as f:
        db = json.load(f)

    pos, flags, fields = [], {}, {}
    i = 0
    while i < len(argv):
        a = argv[i]
        if a.startswith("-") and a != "-":
            name, eq, value = a.partition("=")
            if name not in BOOLS and not eq:
                i += 1
                value = argv[i] if i < len(argv) else ""
            name = SHORT.get(name, name)
            if name in ("--field", "--raw-field") and "=" in value:
                key, _, val = value.partition("=")
                fields[key] = val
            elif name == "--field" and argv[0] != "api":
                flags["--body"] = sys.stdin.read() if value == "-" else open(value).read()
            elif name == "--body-file":
                flags["--body"] = sys.stdin.read() if value == "-" else open(value).read()
            else:
                flags[name] = value
        else:
            pos.append(a)
        i += 1

    out = handle(db, pos, flags, fields)
    with open(os.environ["GH_DB"], "w") as f:
        json.dump(db, f)
    if out is None:
        return
    if "--json" in flags:
        keep = flags["--json"].split(",")
        cut = lambda row: {k: row.get(k) for k in keep}
        out = [cut(r) for r in out] if isinstance(out, list) else cut(out)
    text = out if isinstance(out, str) else json.dumps(out)
    if "--jq" in flags:
        res = subprocess.run(["jq", "-r", flags["--jq"]], input=text, text=True, capture_output=True)
        if res.returncode:
            fail(res.stderr)
        text = res.stdout.rstrip("\n")
    print(text)


def number(selector):
    m = re.search(r"(\d+)/?$", selector)
    return m.group(1) if m else ""


def find_pr(db, selector):
    for pr in db["prs"]:
        if selector in (str(pr["number"]), pr["headRefName"], pr["url"], "#%d" % pr["number"]):
            return pr
    fail("no pull requests found for %r" % selector)


def issue(db, selector):
    n = number(selector)
    if n not in db["issues"]:
        fail("GraphQL: Could not resolve to an issue with the number of %s" % n)
    return db["issues"][n]


def search(db, query):
    ids = re.findall(r"[A-Z]+-\d+", query)
    return [dict(p, commits={"nodes": []}) for p in db["prs"]
            if any(re.search(re.escape(i) + r"(?!\d)", p["title"] + " " + p["headRefName"]) for i in ids)]


def close_issue(row, reason):
    row["state"], row["stateReason"] = "CLOSED", (reason or "completed").upper().replace(" ", "_")


def comment(row, body):
    row["comments"].append({"id": "c%d" % len(row["comments"]), "body": body, "author": {"login": "me"},
                            "createdAt": "2026-12-20T00:00:00Z", "url": row["url"] + "#c"})


def handle(db, pos, flags, fields):
    area, verb = (pos + ["", ""])[:2]
    arg = pos[2] if len(pos) > 2 else ""
    if area == "auth":
        return "Logged in"
    if area == "repo":
        return {"squashMergeAllowed": True, "mergeCommitAllowed": True, "rebaseMergeAllowed": True,
                "nameWithOwner": "acme/app", "defaultBranchRef": {"name": "main"}, "owner": {"login": "acme"},
                "name": "app", "url": "https://github.com/acme/app"}
    if area == "issue":
        if verb == "list":
            want = "ALL" if "--all" in flags else flags.get("--state", "open").upper()
            return [i for i in db["issues"].values() if want == "ALL" or i["state"] == want]
        row = issue(db, arg)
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
            want = flags.get("--state", "open").upper()
            rows = [p for p in db["prs"] if want == "ALL" or p["state"] == want]
            if "--head" in flags:
                rows = [p for p in rows if p["headRefName"] == flags["--head"]]
            if "--base" in flags:
                rows = [p for p in rows if p["baseRefName"] == flags["--base"]]
            if "--search" in flags:
                words = re.findall(r"[A-Z]+-\d+", flags["--search"])
                heads = re.findall(r"head:(\S+)", flags["--search"])
                rows = [p for p in rows if any(w in p["title"] + p["headRefName"] for w in words)
                        or any(p["headRefName"].startswith(h) for h in heads)]
            return rows
        pr = find_pr(db, arg)
        if verb == "close":
            pr["state"] = "CLOSED"
            if "--comment" in flags:
                comment(pr, flags["--comment"])
            if "--delete-branch" in flags or "-d" in flags:
                delete_branch(pr["headRefName"])
        elif verb == "comment":
            comment(pr, flags.get("--body", ""))
        elif verb == "merge":
            pr["state"] = "MERGED"
        elif verb == "checks":
            return []
        elif verb == "view":
            return pr
        return pr["url"]
    if area == "run":
        return runs(db, verb, flags)
    if area == "api":
        return api(db, verb, flags, fields)
    return {}


def runs(db, verb, flags):
    # the workflow run appears after `run_delay` lists, as it does on GitHub
    if verb == "list":
        if db.get("run_delay", 0) > 0:
            db["run_delay"] -= 1
            return []
        tag = flags.get("--branch", db.get("run_tag", ""))
        sha = subprocess.run(["git", "--git-dir", os.environ["ORIGIN"], "rev-parse", "-q", "--verify", tag + "^{commit}"],
                             capture_output=True, text=True).stdout.strip()
        if not sha:
            return []
        db["run_tag"] = tag
        done = db.get("run_seen", False)
        return [run(db, tag, sha, done)]
    db["run_seen"] = True
    ok = db.get("run_ok", True)
    if verb == "watch":
        if not ok and "--exit-status" in flags:
            fail("the run failed")
        return "run finished"
    return run(db, db.get("run_tag", ""), "", True)


def run(db, tag, sha, done):
    return {"databaseId": 77, "headSha": sha, "headBranch": tag, "status": "completed" if done else "in_progress",
            "conclusion": ("success" if db.get("run_ok", True) else "failure") if done else "",
            "url": "https://github.com/acme/app/actions/runs/77", "workflowName": "release", "name": "release",
            "event": "push", "createdAt": "2026-12-20T00:00:00Z"}


def delete_branch(name):
    subprocess.run(["git", "--git-dir", os.environ["ORIGIN"], "update-ref", "-d", "refs/heads/" + name], check=False)


def api(db, path, flags, fields):
    method = flags.get("--method", "GET").upper()
    if path == "user":
        return {"login": "me"}
    if path == "graphql":
        query = fields.get("query", "")
        if "closeIssue" in query or "updateIssue" in query:
            m = re.search(r"DUPLICATE|NOT_PLANNED|COMPLETED", query + json.dumps(fields))
            for row in db["issues"].values():
                if row["id"] in json.dumps(fields) + query:
                    close_issue(row, m.group(0) if m else None)
        # an aliased search per variable: `t0: search(query: $t0, ...)`
        found = {alias: {"issueCount": 0, "nodes": search(db, fields.get(var, "")), "pageInfo": {"hasNextPage": False}}
                 for alias, var in re.findall(r"(\w+): search\(query: \$(\w+)", query)}
        if found:
            return {"data": found}
        node = {"id": "I_1", "projectItems": {"nodes": []}, "prev": {"nodes": []}, "head": {"nodes": []}}
        return {"data": {"repository": {"pullRequest": node, "issue": node, "planningStatuses": {"nodes": []}}}}
    if m := re.search(r"git/refs/heads/(.+)$", path):
        if method == "DELETE":
            delete_branch(m.group(1).replace("%2F", "/"))
        return None
    if m := re.search(r"issues/(\d+)(/\w+)?$", path):
        if m.group(2) == "/comments" and method == "POST":
            comment(issue(db, m.group(1)), fields.get("body", ""))
            return {"id": 1, "html_url": "https://github.com/acme/app/issues/1#c"}
        if m.group(2):
            return []
        row = issue(db, m.group(1))
        if method == "PATCH" and fields.get("state") == "closed":
            close_issue(row, fields.get("state_reason"))
        return {"number": row["number"], "title": row["title"], "state": row["state"].lower(), "body": row["body"],
                "html_url": row["url"], "node_id": row["id"], "id": row["number"], "labels": []}
    return [] if "--paginate" in flags or method == "GET" else {}


main()
