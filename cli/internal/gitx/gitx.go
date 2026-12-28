// Package gitx is the binary's one door to git. Everything goes through
// Exec, a variable so a test can answer git without a checkout. No go-git.
package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Exec runs git with args in dir and returns trimmed stdout. A non-zero
// exit is an *ExitError carrying git's own stderr, which names the cause
// better than any wrapper could, and the code, which Read needs.
var Exec = func(ctx context.Context, dir string, args ...string) (string, error) {
	sub := remoteSubcommand(args)
	network := sub != ""

	// push and pull run the user's hooks, which may take longer than any
	// fair bound. The keepalive alone ends their dead connections.
	bounded := sub == "fetch" || sub == "ls-remote"
	if bounded {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, NetworkTimeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir

	if network {
		// ssh inherits git's stderr: without a delay, a killed git still
		// leaves Output waiting on the ssh that holds the pipe
		cmd.WaitDelay = networkWaitDelay

		if ssh := keepaliveSSH(ctx, dir); ssh != "" {
			cmd.Env = append(os.Environ(), "GIT_SSH_COMMAND="+ssh)
		}
	}

	var stderr strings.Builder

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && ctx.Err() == nil {
			return "", &ExitError{
				Args:   args,
				Code:   exit.ExitCode(),
				Stdout: strings.TrimSpace(string(out)),
				Stderr: strings.TrimSpace(stderr.String()),
			}
		}

		if bounded && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("git %s: the remote did not answer within %s", args[0], NetworkTimeout)
		}

		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("git %s: %s", args[0], msg)
		}

		return "", fmt.Errorf("git %s: %w", args[0], err)
	}

	return strings.TrimSpace(string(out)), nil
}

// NetworkTimeout bounds one fetch or ls-remote. The ssh keepalive ends a
// dead connection far sooner, so this only catches a remote that keeps the
// connection alive and never answers.
var NetworkTimeout = 5 * time.Minute

const networkWaitDelay = 5 * time.Second

// keepalive makes a connection left dead by a sleeping machine fail within
// a minute rather than wait on it for hours.
const keepalive = "ssh -o ServerAliveInterval=15 -o ServerAliveCountMax=4 -o ConnectTimeout=20"

// remoteSubcommand is the git subcommand when it reaches the remote, and ""
// for any other. It reads past the global options before it, which are
// `-C <dir>` and `-c <k=v>`.
func remoteSubcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-C" || a == "-c":
			i++
		case strings.HasPrefix(a, "-"):
		case slices.Contains([]string{"fetch", "push", "pull", "ls-remote"}, a):
			return a
		default:
			return ""
		}
	}

	return ""
}

// keepaliveSSH is the ssh command to run git's network calls with, "" when
// the user chose one already, which always wins.
func keepaliveSSH(ctx context.Context, dir string) string {
	if os.Getenv("GIT_SSH_COMMAND") != "" || os.Getenv("GIT_SSH") != "" {
		return ""
	}

	cmd := exec.CommandContext(ctx, "git", "config", "--get", "core.sshCommand")
	cmd.Dir = dir

	if out, err := cmd.Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		return ""
	}

	return keepalive
}

// An ExitError is git having run and exited non-zero. Stdout is what git
// printed before exiting, for the reads whose exit 1 carries an answer
// (merge-tree names the conflicting files that way).
type ExitError struct {
	Args   []string
	Code   int
	Stdout string
	Stderr string
}

func (e *ExitError) Error() string {
	if e.Stderr != "" {
		return fmt.Sprintf("git %s: %s", e.Args[0], e.Stderr)
	}

	return fmt.Sprintf("git %s: exit status %d", e.Args[0], e.Code)
}

// absent reports whether err is git's exit 1, which the quiet forms of a
// read (`config --get`, `rev-parse -q --verify`, `symbolic-ref -q`,
// `merge-base --is-ancestor`) use for "not there" or "no".
func absent(err error) bool {
	exit, ok := errors.AsType[*ExitError](err)

	return ok && exit.Code == 1
}

// Toplevel is the root of the checkout dir is in; every reader of the
// checkout root asks here, so they agree on one answer.
func Toplevel(ctx context.Context, dir string) (string, error) {
	return Exec(ctx, dir, "rev-parse", "--show-toplevel")
}

// Out runs git and returns trimmed stdout, or "" on any error. It cannot
// tell "not there" from "git failed", so it is for display only: a read
// that decides what f10 does next goes through Read.
func Out(ctx context.Context, dir string, args ...string) string {
	out, err := Exec(ctx, dir, args...)
	if err != nil {
		return ""
	}

	return out
}

// Read runs a quiet git read: exit 0 is the value, exit 1 absent with no
// error, anything else the error. A form whose "not there" exits 128 (a
// rev-parse --verify without -q) reads absence as an error, which halts.
func Read(ctx context.Context, dir string, args ...string) (string, bool, error) {
	out, err := Exec(ctx, dir, args...)

	switch {
	case err == nil:
		return out, true, nil
	case absent(err):
		return "", false, nil
	default:
		return "", false, err
	}
}

// Config is one local config value; absent is "" with no error.
func Config(ctx context.Context, dir, key string) (string, error) {
	v, _, err := Read(ctx, dir, "config", "--get", key)

	return v, err
}

// Ref is the sha ref names, "" with no error when there is no such ref.
func Ref(ctx context.Context, dir, ref string) (string, error) {
	sha, _, err := Read(ctx, dir, "rev-parse", "-q", "--verify", ref)

	return sha, err
}

// Refs lists the refs matching for-each-ref patterns as branch names,
// `refs/heads/` and `refs/remotes/` stripped. The full refname is asked for
// since git shortens to `heads/x` when a tag shares the name.
func Refs(ctx context.Context, dir string, patterns ...string) ([]string, error) {
	args := append([]string{"for-each-ref", "--format=%(refname)"}, patterns...)

	out, err := Exec(ctx, dir, args...)
	if err != nil {
		return nil, err
	}

	refs := strings.Fields(out)
	for i, r := range refs {
		refs[i] = strings.TrimPrefix(strings.TrimPrefix(r, "refs/heads/"), "refs/remotes/")
	}

	return refs, nil
}

// A Worktree is one checkout git knows about.
type Worktree struct {
	Path   string
	Branch string // short name; "" when detached or bare
}

// Worktrees lists every checkout of the repo dir belongs to, the main one
// first, as `git worktree list --porcelain` reports them.
func Worktrees(ctx context.Context, dir string) ([]Worktree, error) {
	out, err := Exec(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}

	return parseWorktrees(out), nil
}

func parseWorktrees(out string) []Worktree {
	var (
		list []Worktree
		cur  *Worktree
	)

	for line := range strings.SplitSeq(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			list = append(list, Worktree{Path: strings.TrimPrefix(line, "worktree ")})
			cur = &list[len(list)-1]
		case cur != nil && strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		}
	}

	return list
}

// AddWorktree checks branch out at path. With create, the branch is made
// from base - git's HEAD when base is "" - and must not exist yet;
// otherwise it must.
func AddWorktree(ctx context.Context, dir, path, branch, base string, create bool) error {
	args := []string{"worktree", "add"}

	if create {
		args = append(args, "-b", branch, path)
		if base != "" {
			args = append(args, base)
		}
	} else {
		args = append(args, path, branch)
	}

	_, err := Exec(ctx, dir, args...)

	return err
}

// Fetch updates every remote-tracking branch from origin.
func Fetch(ctx context.Context, dir string) error {
	_, err := Exec(ctx, dir, "fetch", "origin")

	return err
}

// FetchRef fetches one ref from origin into FETCH_HEAD: a closed request's
// head, which no branch holds once its branch is deleted.
func FetchRef(ctx context.Context, dir, refspec string) error {
	_, err := Exec(ctx, dir, "fetch", "origin", refspec)

	return err
}

// TrackBranch creates local branch tracking origin's of the same name, so a
// pull or push in its worktree needs no upstream set. force moves an existing
// branch there, which git refuses while a worktree has it checked out.
func TrackBranch(ctx context.Context, dir, branch string, force bool) error {
	args := []string{"branch", "--track", branch, "origin/" + branch}
	if force {
		args = []string{"branch", "--force", "--track", branch, "origin/" + branch}
	}

	_, err := Exec(ctx, dir, args...)

	return err
}

// SetConfig writes one local config entry. Local config never leaves the
// machine, which makes it the place for a per-branch fact in stealth mode.
func SetConfig(ctx context.Context, dir, key, value string) error {
	_, err := Exec(ctx, dir, "config", key, value)

	return err
}

// Status lists `status --porcelain`'s lines, empty for a clean tree. Ignored
// files are not listed, so an excluded .f10/ never counts.
func Status(ctx context.Context, dir string) ([]string, error) {
	out, err := Exec(ctx, dir, "status", "--porcelain")
	if err != nil {
		return nil, err
	}

	if out == "" {
		return nil, nil
	}

	return strings.Split(out, "\n"), nil
}

// Branch is the branch checked out in dir, "" with no error on a detached
// HEAD; unlike CurrentBranch, a git failure is an error, for a caller that
// acts on the answer.
func Branch(ctx context.Context, dir string) (string, error) {
	return Exec(ctx, dir, "branch", "--show-current")
}

// WorkedBranch is the branch dir has checked out, or the one a stopped
// rebase is rebasing: a rebase detaches HEAD and keeps the name in its
// state directory. "" with no error when neither names one.
func WorkedBranch(ctx context.Context, dir string) (string, error) {
	branch, err := Branch(ctx, dir)
	if err != nil || branch != "" {
		return branch, err
	}

	for _, sub := range []string{"rebase-merge", "rebase-apply"} {
		path, err := gitPath(ctx, dir, sub)
		if err != nil {
			return "", err
		}

		if name, ok := strings.CutPrefix(readTrim(filepath.Join(path, "head-name")), "refs/heads/"); ok {
			return name, nil
		}
	}

	return "", nil
}

// CurrentBranch is the branch dir has checked out, or "" when detached.
func CurrentBranch(ctx context.Context, dir string) string {
	return Out(ctx, dir, "branch", "--show-current")
}

// IsAncestor reports whether commit is reachable from ref: git answers
// with exit 0 or 1. An unknown object is a no too, since a recorded sha may
// name a commit squashed away; anything else is an error.
func IsAncestor(ctx context.Context, dir, commit, ref string) (bool, error) {
	_, err := Exec(ctx, dir, "merge-base", "--is-ancestor", commit, ref)

	switch {
	case err == nil:
		return true, nil
	case absent(err) || UnknownObject(err):
		return false, nil
	default:
		return false, err
	}
}

// MergeBase is the best common ancestor of a and b, or "" when they share none.
func MergeBase(ctx context.Context, dir, a, b string) (string, error) {
	sha, _, err := Read(ctx, dir, "merge-base", a, b)

	return sha, err
}

// quiet reports a git exit with nothing on stderr.
func quiet(err error) bool {
	exit, ok := errors.AsType[*ExitError](err)

	return ok && exit.Stderr == ""
}

// UnknownObject reports git refusing a sha the clone does not have.
func UnknownObject(err error) bool {
	exit, ok := errors.AsType[*ExitError](err)

	return ok && (strings.Contains(exit.Stderr, "Not a valid") || strings.Contains(exit.Stderr, "bad object") ||
		strings.Contains(exit.Stderr, "unknown commit"))
}

// A Cherry is a commit whose patch another ref lacks, as `git cherry` lists it.
type Cherry struct {
	SHA, Subject string
}

// HasCommit reports whether the clone holds the commit sha names.
func HasCommit(ctx context.Context, dir, sha string) bool {
	_, err := Exec(ctx, dir, "cat-file", "-e", sha+"^{commit}")

	return err == nil
}

// Unlanded lists the commits on head beyond limit whose patch upstream lacks,
// oldest first. `git cherry` matches by patch id, so a change that landed by
// squash or rebase is found, and skips merge commits; a head behind limit has
// none. A limit the clone lacks is an UnknownObject error.
func Unlanded(ctx context.Context, dir, upstream, head, limit string) ([]Cherry, error) {
	out, err := Exec(ctx, dir, "cherry", "-v", upstream, head, limit)
	if err != nil {
		return nil, err
	}

	var cs []Cherry

	for line := range strings.SplitSeq(out, "\n") {
		mark, rest, _ := strings.Cut(line, " ")
		if mark != "+" {
			continue
		}

		sha, subject, _ := strings.Cut(rest, " ")
		cs = append(cs, Cherry{SHA: sha, Subject: subject})
	}

	return cs, nil
}

// UnlandedPast is Unlanded for a merged request's head: what tip holds
// beyond head that upstream lacks too. A tip that only merged upstream in has
// none. A head the clone never saw (its branch deleted on origin after
// someone else's push) is fetched by sha first.
func UnlandedPast(ctx context.Context, dir, upstream, tip, head string) ([]Cherry, error) {
	lost, err := Unlanded(ctx, dir, upstream, tip, head)
	if err == nil || !UnknownObject(err) {
		return lost, err
	}

	if err := FetchCommit(ctx, dir, head); err != nil {
		return nil, fmt.Errorf("fetching its head %s: %w", ShortSHA(head), err)
	}

	return Unlanded(ctx, dir, upstream, tip, head)
}

// MergesCleanly tries the merge in memory, nothing checked out or written.
// git exits 1 both for a conflict (on stdout) and for a ref it cannot merge
// (on stderr), which is an error. Not --quiet: git 2.56 exits 0 with it.
func MergesCleanly(ctx context.Context, dir, base, head string) (bool, error) {
	_, err := Exec(ctx, dir, "merge-tree", "--write-tree", base, head)

	switch {
	case err == nil:
		return true, nil
	case absent(err) && quiet(err):
		return false, nil
	default:
		return false, err
	}
}

// A Conflict is one path a merge would conflict on, with the blob each stage
// brought (1 the merge base, 2 base's side, 3 head's side, "" where a side
// lacks the path); two on a path are the same only when their blobs are.
type Conflict struct {
	Path   string
	Stages [4]string
}

// Key tells this conflict from another on the same path.
func (c Conflict) Key() string {
	return c.Path + "@" + strings.Join(c.Stages[1:], "/")
}

// Conflicts is what head conflicts on in base, sorted by path, tried in
// memory as MergesCleanly does; nil is a clean merge. git exits 1 with a stage
// line per conflicted path on stdout, and on stderr for a ref it cannot
// merge, which is an error.
func Conflicts(ctx context.Context, dir, base, head string) ([]Conflict, error) {
	_, err := Exec(ctx, dir, "merge-tree", "--write-tree", "--no-messages", base, head)

	switch {
	case err == nil:
		return nil, nil
	case absent(err) && quiet(err):
	default:
		return nil, err
	}

	exit, _ := errors.AsType[*ExitError](err)
	_, rest, _ := strings.Cut(exit.Stdout, "\n")
	byPath := map[string]*Conflict{}

	for line := range strings.SplitSeq(rest, "\n") {
		info, path, ok := strings.Cut(line, "\t")
		fields := strings.Fields(info)

		if !ok || len(fields) != 3 {
			continue
		}

		stage, err := strconv.Atoi(fields[2])
		if err != nil || stage < 1 || stage > 3 {
			continue
		}

		c := byPath[path]
		if c == nil {
			c = &Conflict{Path: path}
			byPath[path] = c
		}

		c.Stages[stage] = fields[1]
	}

	conflicts := make([]Conflict, 0, len(byPath))
	for _, c := range byPath {
		conflicts = append(conflicts, *c)
	}

	slices.SortFunc(conflicts, func(a, b Conflict) int { return strings.Compare(a.Path, b.Path) })

	return conflicts, nil
}

// MergeTree is the tree of head merged into base, built in memory as
// MergesCleanly tries it; a conflict is an error.
func MergeTree(ctx context.Context, dir, base, head string) (string, error) {
	out, err := Exec(ctx, dir, "merge-tree", "--write-tree", base, head)
	if err != nil {
		return "", err
	}

	tree, _, _ := strings.Cut(out, "\n")

	return tree, nil
}

// MergeTreeFrom is MergeTree with an explicit merge base, so only
// mergeBase..head lands on base. "" takes MergeTree's own merge base.
func MergeTreeFrom(ctx context.Context, dir, mergeBase, base, head string) (string, error) {
	if mergeBase == "" {
		return MergeTree(ctx, dir, base, head)
	}

	out, err := Exec(ctx, dir, "merge-tree", "--write-tree", "--merge-base="+mergeBase, base, head)
	if err != nil {
		return "", err
	}

	tree, _, _ := strings.Cut(out, "\n")

	return tree, nil
}

// CommitTree writes a commit of tree on parents with a message of one
// paragraph per part, and returns its sha. No ref moves.
func CommitTree(ctx context.Context, dir, tree string, parents []string, message ...string) (string, error) {
	args := []string{"commit-tree", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}

	for _, m := range message {
		args = append(args, "-m", m)
	}

	return Exec(ctx, dir, args...)
}

// UpdateRef moves ref to sha while it still points at old.
func UpdateRef(ctx context.Context, dir, ref, sha, old string) error {
	_, err := Exec(ctx, dir, "update-ref", ref, sha, old)

	return err
}

// Push sends HEAD to origin's branch. A lease (the sha origin had when the
// caller read it) forces the push only while origin still has it, which a
// rebased branch needs; "" pushes a fast-forward and nothing else.
func Push(ctx context.Context, dir, branch, lease string) error {
	args := []string{"push", "origin", "HEAD:refs/heads/" + branch}
	if lease != "" {
		args = []string{
			"push",
			"--force-with-lease=refs/heads/" + branch + ":" + lease,
			"origin",
			"HEAD:refs/heads/" + branch,
		}
	}

	_, err := Exec(ctx, dir, args...)

	return err
}

// pullLockWaits are the pauses before each retry of a git that lost a ref
// lock; their sum bounds the wait, since a crashed git's lock never clears.
var pullLockWaits = []time.Duration{
	100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond,
	800 * time.Millisecond, 1600 * time.Millisecond,
}

// PullFF fast-forwards the checked-out branch from its upstream, and fails
// rather than merge when it cannot.
func PullFF(ctx context.Context, dir string) error {
	return retryRefLock(ctx, dir, "pull", "--ff-only")
}

// retryRefLock runs git, again after a pause when it lost a ref's lock: a ref
// another git holds is busy only while that git runs.
func retryRefLock(ctx context.Context, dir string, args ...string) error {
	for i := 0; ; i++ {
		_, err := Exec(ctx, dir, args...)
		if err == nil || i >= len(pullLockWaits) || !RefLocked(err) {
			return err
		}

		select {
		case <-ctx.Done():
			return err
		case <-time.After(pullLockWaits[i]):
		}
	}
}

// refLockMarks are git's words for a ref it could not take: the lock file
// exists, or the ref moved between git's read and its write.
var refLockMarks = []string{"cannot lock ref", "unable to update local ref", "some local refs could not be updated"}

// RefLocked reports whether git failed for want of a ref's lock. A stale
// ref says the same words, but no wait clears it (StaleRef).
func RefLocked(err error) bool {
	return stderrHas(err, refLockMarks) && !StaleRef(err)
}

// staleRefMarks are git's words for a remote-tracking ref in the way of a
// new one, as when origin replaced foo with foo/bar: only a prune clears it.
var staleRefMarks = []string{"exists; cannot create", "remote prune"}

// StaleRef reports whether git failed on a remote-tracking ref that only
// `git remote prune origin` removes.
func StaleRef(err error) bool {
	return stderrHas(err, staleRefMarks)
}

// divergedMarks are git's refusals to move a branch that is not behind:
// pull --ff-only's, old and new, and a fetch into a branch's.
var divergedMarks = []string{"Not possible to fast-forward", "Diverging branches", "non-fast-forward"}

// Diverged reports whether git refused a fast-forward because the local
// branch holds commits its upstream lacks.
func Diverged(err error) bool {
	return stderrHas(err, divergedMarks)
}

func stderrHas(err error, marks []string) bool {
	exit, ok := errors.AsType[*ExitError](err)
	if !ok {
		return false
	}

	return slices.ContainsFunc(marks, func(m string) bool { return strings.Contains(exit.Stderr, m) })
}

// FetchInto updates local branch from origin's branch of the same name
// without touching the checkout: git fast-forwards a branch that is not
// checked out and refuses anything else.
func FetchInto(ctx context.Context, dir, branch string) error {
	return retryRefLock(ctx, dir, "fetch", "origin", branch+":"+branch)
}

// FetchCommit brings one commit over from origin by sha: a request's head
// after its branch was deleted there, which GitHub and GitLab still serve.
func FetchCommit(ctx context.Context, dir, sha string) error {
	_, err := Exec(ctx, dir, "fetch", "--quiet", "origin", sha)

	return err
}

// Switch checks out branch in dir. A dirty tree can make git refuse, which
// callers rule out first.
func Switch(ctx context.Context, dir, branch string) error {
	_, err := Exec(ctx, dir, "switch", branch)

	return err
}

// RemoveWorktree removes the checkout at path. A dirty tree makes git
// refuse, which callers rule out first.
func RemoveWorktree(ctx context.Context, dir, path string) error {
	_, err := Exec(ctx, dir, "worktree", "remove", path)

	return err
}

// DeleteBranch deletes the local branch whether or not git sees it as merged:
// a squash or rebase merge leaves no trace git recognises, so the caller's
// proof is the host's. The branch's config section goes with it.
func DeleteBranch(ctx context.Context, dir, branch string) error {
	_, err := Exec(ctx, dir, "branch", "-D", branch)

	return err
}

// DeleteRemoteRef drops the local copy of origin's branch, which a branch
// deleted through the host's API leaves behind until a pruning fetch. git
// deletes a ref that is not there without complaint.
func DeleteRemoteRef(ctx context.Context, dir, branch string) error {
	_, err := Exec(ctx, dir, "update-ref", "-d", "refs/remotes/origin/"+branch)

	return err
}

// RemoteBranchExists asks origin whether it still has branch, which is the
// one git read here that reaches the network. A checkout with no origin has
// no branch there.
func RemoteBranchExists(ctx context.Context, dir, branch string) (bool, error) {
	out, err := Exec(ctx, dir, "ls-remote", "--heads", "origin", branch)
	if err != nil {
		if has, herr := HasOrigin(ctx, dir); herr == nil && !has {
			return false, nil
		}

		return false, err
	}

	return out != "", nil
}

// HasOrigin reports whether the checkout has an origin remote. A config git
// cannot read is an error, never "no origin".
func HasOrigin(ctx context.Context, dir string) (bool, error) {
	url, err := Config(ctx, dir, "remote.origin.url")
	if err != nil {
		return false, fmt.Errorf("reading origin: %w", err)
	}

	return url != "", nil
}

// RemoteBranches is every branch origin has, name to tip sha, in one
// network read. A checkout with no origin has none.
func RemoteBranches(ctx context.Context, dir string) (map[string]string, error) {
	if Out(ctx, dir, "remote", "get-url", "origin") == "" {
		return map[string]string{}, nil
	}

	out, err := Exec(ctx, dir, "ls-remote", "--heads", "origin")
	if err != nil {
		return nil, err
	}

	branches := map[string]string{}

	for line := range strings.Lines(out) {
		sha, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok {
			branches[strings.TrimPrefix(name, "refs/heads/")] = sha
		}
	}

	return branches, nil
}

// A ConfigEntry is one key and its value as `config --get-regexp` lists them.
type ConfigEntry struct {
	Key   string
	Value string
}

// ConfigEntries lists the local config entries whose key matches pattern,
// in git's order. No match is an empty list, not an error: git exits 1 for
// it.
func ConfigEntries(ctx context.Context, dir, pattern string) ([]ConfigEntry, error) {
	out, _, err := Read(ctx, dir, "config", "--get-regexp", pattern)
	if err != nil || out == "" {
		return nil, err
	}

	var entries []ConfigEntry

	for line := range strings.SplitSeq(out, "\n") {
		key, value, _ := strings.Cut(line, " ")
		entries = append(entries, ConfigEntry{Key: key, Value: value})
	}

	return entries, nil
}

// UnsetConfig removes one entry from the repository's local config.
func UnsetConfig(ctx context.Context, dir, key string) error {
	_, err := Exec(ctx, dir, "config", "--unset", key)

	return err
}

// SamePath compares two worktree paths with symlinks resolved where they exist.
func SamePath(a, b string) bool {
	return Resolved(a) == Resolved(b)
}

// Resolved is the path with symlinks resolved. A component that does not
// exist - a removed or never-created path - keeps its name below the
// longest prefix that does, so two spellings of one place still compare.
func Resolved(p string) string {
	p = filepath.Clean(p)

	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}

	parent := filepath.Dir(p)
	if parent == p {
		return p
	}

	return filepath.Join(Resolved(parent), filepath.Base(p))
}

// Inside says path is root or lies below it, both compared with symlinks
// resolved, so two spellings of one place agree.
func Inside(path, root string) bool {
	rel, err := filepath.Rel(Resolved(root), Resolved(path))
	if err != nil {
		return false
	}

	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// StatusPaths is Status limited to paths: the lines for what changed under
// them, untracked files included.
func StatusPaths(ctx context.Context, dir string, paths ...string) ([]string, error) {
	out, err := Exec(ctx, dir, append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}

	if out == "" {
		return nil, nil
	}

	return strings.Split(out, "\n"), nil
}

// IgnoredUnder lists the files at or under path that git ignores, which a
// commit of path would then leave out with no error.
func IgnoredUnder(ctx context.Context, dir, path string) ([]string, error) {
	out, err := Exec(ctx, dir, "ls-files", "--others", "--ignored", "--exclude-standard", "--", path)
	if err != nil {
		return nil, err
	}

	if out == "" {
		return nil, nil
	}

	return strings.Split(out, "\n"), nil
}

// CommitPaths commits what changed under paths and nothing else, whatever
// the index already holds, and returns the new commit.
func CommitPaths(ctx context.Context, dir, message string, paths ...string) (string, error) {
	if _, err := Exec(ctx, dir, append([]string{"add", "-A", "--"}, paths...)...); err != nil {
		return "", err
	}

	if _, err := Exec(ctx, dir, append([]string{"commit", "-q", "-m", message, "--"}, paths...)...); err != nil {
		return "", err
	}

	return Exec(ctx, dir, "rev-parse", "HEAD")
}
