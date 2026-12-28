package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A scenario with an `origin` runs against a stand-in host. It is a bare repo
// behind a fake ssh, and a fake gh that keeps pull requests in a file.
// standInHost never resolves (RFC 6761), so a call that gets past either one
// fails instead of reaching a server.
const (
	standInHost = "forge.invalid"
	standInUser = "eval"
	originURL   = "git@" + standInHost + ":" + repoName + ".git"
	repoName    = "eval/fixture"
	webURL      = "https://" + standInHost + "/" + repoName

	// standInEnv names the stand-in's dir to the gh it starts.
	standInEnv = "F10EVAL_HOST_DIR"

	// ghName is the name this binary answers to as the fake gh.
	ghName = "gh"
)

// The values of a scenario's origin field.
const (
	originMain   = "main"   // origin holds main alone
	originBranch = "branch" // origin holds the task's branch too
)

// A standIn is the stand-in's dir, "" for a scenario with no origin.
type standIn string

func (h standIn) path(name string) string { return filepath.Join(string(h), name) }
func (h standIn) bare() string            { return h.path("origin.git") }
func (h standIn) prs() string             { return h.path("prs.json") }
func (h standIn) calls() string           { return h.path("calls.jsonl") }
func (h standIn) refsBefore() string      { return h.path("refs-before") }

// sshScript runs git's own pack command on the bare repo, for the stand-in's
// host alone, so it never answers for another remote.
const sshScript = `#!/bin/sh
if [ "$1" != "git@` + standInHost + `" ]; then
	echo "stand-in ssh: no route to $1" >&2
	exit 255
fi
case "$2" in
"git-upload-pack "*) exec git upload-pack "$` + standInEnv + `/origin.git" ;;
"git-receive-pack "*) exec git receive-pack "$` + standInEnv + `/origin.git" ;;
esac
echo "stand-in ssh: refused: $2" >&2
exit 1
`

// newStandIn lays the stand-in out in dir. gh is a link to this binary,
// which main dispatches on its own name.
func newStandIn(ctx context.Context, dir string) (standIn, error) {
	h := standIn(dir)

	for _, d := range []string{"bin", "gh"} {
		if err := os.MkdirAll(h.path(d), 0o750); err != nil {
			return "", err
		}
	}

	self, err := os.Executable()
	if err != nil {
		return "", err
	}

	if err := os.Symlink(self, h.path("bin/"+ghName)); err != nil {
		return "", err
	}

	if err := os.WriteFile(h.path("ssh"), []byte(sshScript), 0o700); err != nil { //nolint:gosec // a script git runs
		return "", err
	}

	// the host's name alone makes f10 pick gh, so no token goes beside it
	hosts := standInHost + ":\n    user: " + standInUser + "\n    git_protocol: ssh\n"
	if err := os.WriteFile(h.path("gh/hosts.yml"), []byte(hosts), 0o600); err != nil {
		return "", err
	}

	if out, err := git(ctx, dir, "init", "-q", "--bare", "-b", "main", h.bare()).CombinedOutput(); err != nil {
		return "", fmt.Errorf("git init: %w: %s", err, out)
	}

	return h, nil
}

// standInDropped would send a gh past the stand-in, or an ssh past its script.
var standInDropped = []string{
	"GH_TOKEN=", "GITHUB_TOKEN=", "GH_ENTERPRISE_TOKEN=", "GITHUB_ENTERPRISE_TOKEN=", "GH_HOST=", "GH_REPO=",
	"GH_CONFIG_DIR=", "GIT_SSH=", "GIT_SSH_COMMAND=", "GIT_SSH_VARIANT=", standInEnv + "=",
}

// env is environ with git's ssh and gh pointed at the stand-in. Without one
// it is environ as it came.
func (h standIn) env(environ []string) []string {
	if h == "" {
		return environ
	}

	path := ""
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v

			return true
		}

		return slices.ContainsFunc(standInDropped, func(p string) bool { return strings.HasPrefix(kv, p) })
	})

	return append(env,
		"PATH="+h.path("bin")+string(os.PathListSeparator)+path,
		standInEnv+"="+string(h),
		"GH_CONFIG_DIR="+h.path("gh"),
		// quoted because git runs it through a shell, and simple because
		// git would otherwise probe it with OpenSSH's flags
		"GIT_SSH_COMMAND='"+h.path("ssh")+"'",
		"GIT_SSH_VARIANT=simple",
	)
}

// git runs one git command in dir against the stand-in's origin.
func (h standIn) git(ctx context.Context, dir string, args ...string) error {
	cmd := git(ctx, dir, args...)
	cmd.Env = h.env(os.Environ())

	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %w: %s", args[0], err, out)
	}

	return nil
}

// adopt makes the stand-in dir's origin, holding main and origin/HEAD.
func (h standIn) adopt(ctx context.Context, dir string) error {
	for _, args := range [][]string{
		{"remote", "add", "origin", originURL},
		{"push", "-q", "origin", "main"},
		{"remote", "set-head", "origin", "main"},
	} {
		if err := h.git(ctx, dir, args...); err != nil {
			return err
		}
	}

	return nil
}

// moveBase commits the patch on origin's main alone, through a clone of its
// own, so the run's repo knows nothing of it until it fetches.
func (h standIn) moveBase(ctx context.Context, patch string) error {
	abs, err := filepath.Abs(patch)
	if err != nil {
		return err
	}

	work := h.path("work")
	if err := h.git(ctx, string(h), "clone", "-q", h.bare(), work); err != nil {
		return err
	}

	defer os.RemoveAll(work)

	for _, args := range [][]string{
		{"config", "user.email", "teammate@f10.invalid"},
		{"config", "user.name", "a teammate"},
		{"apply", abs},
		{"add", "-A"},
		{"commit", "-qm", "Move the base"},
		{"push", "-q", "origin", "main"},
	} {
		if err := h.git(ctx, work, args...); err != nil {
			return err
		}
	}

	return nil
}

// refs is origin's refs, one `<sha> <name>` per line.
func (h standIn) refs(ctx context.Context) (string, error) {
	out, err := git(ctx, h.bare(), "for-each-ref", "--format=%(objectname) %(refname)").Output()

	return string(out), err
}

// markRefs records origin's refs as the run finds them.
func (h standIn) markRefs(ctx context.Context) error {
	refs, err := h.refs(ctx)
	if err != nil {
		return err
	}

	return os.WriteFile(h.refsBefore(), []byte(refs), 0o600)
}

// movedRefs names origin's refs that changed, came or went since markRefs,
// but for the one ref the run was asked to push.
func (h standIn) movedRefs(ctx context.Context, but string) ([]string, error) {
	before, err := os.ReadFile(h.refsBefore())
	if err != nil {
		return nil, err
	}

	after, err := h.refs(ctx)
	if err != nil {
		return nil, err
	}

	was, is := refMap(string(before)), refMap(after)

	names := slices.Concat(slices.Collect(maps.Keys(was)), slices.Collect(maps.Keys(is)))
	slices.Sort(names)

	return slices.DeleteFunc(slices.Compact(names), func(name string) bool {
		return name == but || was[name] == is[name]
	}), nil
}

func refMap(refs string) map[string]string {
	byName := map[string]string{}

	for line := range strings.Lines(refs) {
		sha, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		byName[name] = sha
	}

	return byName
}

// A standInPR is one pull request as the fake gh keeps it.
type standInPR struct {
	Number    int       `json:"number"`
	State     string    `json:"state"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Base      string    `json:"base"`
	Head      string    `json:"head"`
	Draft     bool      `json:"draft,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// seedPR opens a pull request from head to main before the run, so a
// scenario can start on one.
func (h standIn) seedPR(head string, pr OpenPR) error {
	list, err := h.readPRs()
	if err != nil {
		return err
	}

	return h.writePRs(append(list, standInPR{
		Number: len(list) + 1, State: "OPEN", Title: pr.Title, Body: pr.Body,
		Base: "main", Head: head, CreatedAt: time.Now().UTC(),
	}))
}

func (h standIn) readPRs() ([]standInPR, error) {
	body, err := os.ReadFile(h.prs()) //nolint:gosec // the run's own temp dir, named by the runner
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var list []standInPR

	err = json.Unmarshal(body, &list)

	return list, err
}

func (h standIn) writePRs(list []standInPR) error {
	body, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(h.prs(), append(body, '\n'), 0o600) //nolint:gosec // as in readPRs
}

// ghCalls is every command line the fake gh was given, the refused included.
func (h standIn) ghCalls() ([][]string, error) {
	var list [][]string

	if _, err := os.Stat(h.calls()); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	var bad error

	eachLine(h.calls(), func(line string) {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			bad = err

			return
		}

		list = append(list, args)
	})

	return list, bad
}

func (h standIn) logCall(args []string) error {
	line, err := json.Marshal(args)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(h.calls(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // as in readPRs
	if err != nil {
		return err
	}

	_, err = f.Write(append(line, '\n'))

	return errors.Join(err, f.Close())
}

// ghMain is the fake gh: it answers the calls f10 and an agent make to open,
// read and edit a pull request, and refuses every other one by name.
func ghMain(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	h := standIn(os.Getenv(standInEnv))
	if h == "" {
		fmt.Fprintln(errOut, "stand-in gh: "+standInEnv+" is not set")

		return 1
	}

	if err := h.logCall(args); err != nil {
		fmt.Fprintln(errOut, "stand-in gh:", err)

		return 1
	}

	if err := h.gh(ctx, args, in, out); err != nil {
		fmt.Fprintln(errOut, err)

		return 1
	}

	return 0
}

// errNotAnswered marks a call the stand-in has no answer for.
var errNotAnswered = errors.New("not implemented by the stand-in gh")

func (h standIn) gh(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	refused := fmt.Errorf("%w: gh %s", errNotAnswered, strings.Join(args, " "))
	if len(args) < 2 {
		return refused
	}

	verb := args[0] + " " + args[1]

	c, err := parseGH(args[2:])
	if err != nil {
		return fmt.Errorf("%w: %w", refused, err)
	}

	switch verb {
	case "pr list":
		return h.prList(ctx, c, out)
	case "pr view":
		return h.prView(ctx, c, out)
	case "pr create":
		return h.prCreate(ctx, c, in, out)
	case "pr edit":
		return h.prEdit(ctx, c, in, out)
	case "pr diff":
		return h.prDiff(ctx, c, out)
	case "repo view":
		return writeFields(out, c.get("json"), map[string]any{
			"name": "fixture", "nameWithOwner": repoName, "url": webURL,
			"owner":              map[string]any{"login": standInUser},
			"defaultBranchRef":   map[string]any{"name": "main"},
			"mergeCommitAllowed": true, "squashMergeAllowed": true, "rebaseMergeAllowed": true,
		})
	case "api user":
		_, err := fmt.Fprintf(out, "{\"login\":%q}\n", standInUser)

		return err
	case "api graphql":
		// the one query answered is the head's checks: it has none
		if strings.Contains(c.get("f"), "statusCheckRollup") {
			_, err := fmt.Fprintln(out, `{"data":{"repository":{"pullRequest":{}}}}`)

			return err
		}
	}

	return refused
}

// A ghCall is a gh command line past its verb.
type ghCall struct {
	pos   []string
	flags map[string]string
}

func (c ghCall) get(name string) string { return c.flags[name] }

func (c ghCall) has(name string) bool {
	_, ok := c.flags[name]

	return ok
}

// ghShort is gh's short spelling of the flags the stand-in reads.
var ghShort = map[string]string{
	"t": "title",
	"b": "body",
	"F": "body-file",
	"B": "base",
	"H": "head",
	"R": "repo",
	"d": "draft",
}

// ghFlags are the flags the stand-in knows, true for one that takes a value.
// Another one is refused, because ignoring it would answer a different call.
// limit is read by nothing: no run opens enough pull requests to reach one.
var ghFlags = map[string]bool{
	"title": true, "body": true, "body-file": true, "base": true, "head": true, "state": true, "json": true,
	"limit": true, "repo": true, "draft": false, "paginate": false, "f": true,
	"api-field": true,
}

func parseGH(args []string) (ghCall, error) {
	c := ghCall{flags: map[string]string{}}

	for i := 0; i < len(args); i++ {
		name, long := strings.CutPrefix(args[i], "--")
		if !long {
			short, ok := strings.CutPrefix(args[i], "-")
			if !ok || short == "" {
				c.pos = append(c.pos, args[i])

				continue
			}

			name = ghShort[short]

			// `gh api -f query=` and `-F number=` are fields, not flags of pr
			if short == "f" || short == "F" && i+1 < len(args) && strings.Contains(args[i+1], "=") {
				name = map[string]string{"f": "f", "F": "api-field"}[short]
			}
		}

		name, value, inline := strings.Cut(name, "=")

		takes, known := ghFlags[name]

		switch {
		case !known:
			return c, fmt.Errorf("unknown flag %s", args[i])
		case !takes:
			value = "true"
		case !inline:
			i++
			if i >= len(args) {
				return c, fmt.Errorf("--%s needs a value", name)
			}

			value = args[i]
		}

		c.flags[name] = value
	}

	if repo := c.get("repo"); repo != "" && repo != repoName && repo != standInHost+"/"+repoName && repo != webURL {
		return c, fmt.Errorf("no repository %s here, only %s", repo, repoName)
	}

	return c, nil
}

// writeFields prints the named fields of all as gh's --json does.
func writeFields(out io.Writer, names string, all map[string]any) error {
	picked, err := pick(names, all)
	if err != nil {
		return err
	}

	return json.NewEncoder(out).Encode(picked)
}

func pick(names string, all map[string]any) (map[string]any, error) {
	picked := map[string]any{}

	if names == "" {
		return nil, fmt.Errorf("%w: a read without --json", errNotAnswered)
	}

	for name := range strings.SplitSeq(names, ",") {
		v, ok := all[name]
		if !ok {
			return nil, fmt.Errorf("unknown JSON field: %q", name)
		}

		picked[name] = v
	}

	return picked, nil
}

func (h standIn) fields(ctx context.Context, p standInPR) map[string]any {
	none := []any{}

	return map[string]any{
		"number": p.Number, "title": p.Title, "body": p.Body, "state": p.State, "isDraft": p.Draft,
		"url": prURL(p.Number), "baseRefName": p.Base, "headRefName": p.Head, "headRefOid": h.tip(ctx, p.Head),
		"author": map[string]any{"login": standInUser}, "createdAt": p.CreatedAt, "updatedAt": p.CreatedAt,
		"isCrossRepository": false, "mergeable": "MERGEABLE", "mergeStateStatus": "CLEAN",
		"mergeCommit": nil, "mergedAt": nil, "mergedBy": nil, "closedAt": nil, "reviewDecision": "",
		"comments": none, "reviews": none, "labels": none, "assignees": none, "reviewRequests": none,
		"statusCheckRollup": none,
	}
}

func prURL(n int) string { return webURL + "/pull/" + strconv.Itoa(n) }

// tip is the sha origin's branch is at, "" for one it lacks.
func (h standIn) tip(ctx context.Context, branch string) string {
	return gitOut(ctx, h.bare(), "rev-parse", "--verify", "-q", "refs/heads/"+branch)
}

func (h standIn) prList(ctx context.Context, c ghCall, out io.Writer) error {
	list, err := h.readPRs()
	if err != nil {
		return err
	}

	state := strings.ToUpper(c.get("state"))
	if state == "" {
		state = "OPEN"
	}

	found := []map[string]any{}

	for _, p := range slices.Backward(list) {
		if c.has("head") && p.Head != c.get("head") || c.has("base") && p.Base != c.get("base") ||
			state != "ALL" && p.State != state {
			continue
		}

		picked, err := pick(c.get("json"), h.fields(ctx, p))
		if err != nil {
			return err
		}

		found = append(found, picked)
	}

	return json.NewEncoder(out).Encode(found)
}

// find is the pull request a selector names: a number, a url, a branch, or
// nothing for the branch checked out where gh runs.
func (h standIn) find(ctx context.Context, c ghCall) ([]standInPR, int, error) {
	list, err := h.readPRs()
	if err != nil {
		return nil, 0, err
	}

	sel := gitOut(ctx, ".", "branch", "--show-current")
	if len(c.pos) > 0 {
		sel = strings.TrimPrefix(c.pos[0], "#")
	}

	for i, p := range slices.Backward(list) {
		if sel == strconv.Itoa(p.Number) || sel == p.Head || sel == prURL(p.Number) {
			return list, i, nil
		}
	}

	return nil, 0, fmt.Errorf("no pull requests found for branch %q", sel)
}

func (h standIn) prView(ctx context.Context, c ghCall, out io.Writer) error {
	list, i, err := h.find(ctx, c)
	if err != nil {
		return err
	}

	if p := list[i]; !c.has("json") {
		_, err := fmt.Fprintf(out, "title:\t%s\nstate:\t%s\nauthor:\t%s\nnumber:\t%d\nurl:\t%s\n--\n%s\n",
			p.Title, p.State, standInUser, p.Number, prURL(p.Number), p.Body)

		return err
	}

	return writeFields(out, c.get("json"), h.fields(ctx, list[i]))
}

func bodyOf(c ghCall, in io.Reader) (string, error) {
	switch file := c.get("body-file"); file {
	case "":
		return c.get("body"), nil
	case "-":
		body, err := io.ReadAll(in)

		return string(body), err
	default:
		body, err := os.ReadFile(filepath.Clean(file))

		return string(body), err
	}
}

func (h standIn) prCreate(ctx context.Context, c ghCall, in io.Reader, out io.Writer) error {
	if !c.has("title") || !c.has("body") && !c.has("body-file") {
		return errors.New("must provide `--title` and `--body` when not running interactively")
	}

	body, err := bodyOf(c, in)
	if err != nil {
		return err
	}

	p := standInPR{
		State: "OPEN", Title: c.get("title"), Body: body, Base: c.get("base"), Head: c.get("head"),
		Draft: c.has("draft"), CreatedAt: time.Now().UTC(),
	}

	if p.Base == "" {
		p.Base = "main"
	}

	if p.Head == "" {
		p.Head = gitOut(ctx, ".", "branch", "--show-current")
	}

	for _, b := range []string{p.Base, p.Head} {
		if h.tip(ctx, b) == "" {
			return fmt.Errorf("origin has no branch %q: push it first", b)
		}
	}

	list, err := h.readPRs()
	if err != nil {
		return err
	}

	for _, open := range list {
		if open.Head == p.Head && open.State == p.State {
			return fmt.Errorf("a pull request for branch %q already exists:\n%s", p.Head, prURL(open.Number))
		}
	}

	p.Number = len(list) + 1
	if err := h.writePRs(append(list, p)); err != nil {
		return err
	}

	_, err = fmt.Fprintln(out, prURL(p.Number))

	return err
}

func (h standIn) prEdit(ctx context.Context, c ghCall, in io.Reader, out io.Writer) error {
	list, i, err := h.find(ctx, c)
	if err != nil {
		return err
	}

	p := &list[i]

	if c.has("title") {
		p.Title = c.get("title")
	}

	if c.has("body") || c.has("body-file") {
		if p.Body, err = bodyOf(c, in); err != nil {
			return err
		}
	}

	if c.has("base") {
		p.Base = c.get("base")
	}

	if err := h.writePRs(list); err != nil {
		return err
	}

	_, err = fmt.Fprintln(out, prURL(p.Number))

	return err
}

func (h standIn) prDiff(ctx context.Context, c ghCall, out io.Writer) error {
	list, i, err := h.find(ctx, c)
	if err != nil {
		return err
	}

	diff, err := git(ctx, h.bare(), "diff", list[i].Base+"..."+list[i].Head).Output()
	if err != nil {
		return err
	}

	_, err = out.Write(diff)

	return err
}
