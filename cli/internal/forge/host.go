package forge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/shell"
)

// A Host is one of the two forge CLIs, bound to the checkout it answers
// for, or to a repository named outright where no checkout exists.
type Host struct {
	Name string // "gh" or "glab"
	Dir  string // the checkout the CLI reads the remote from
	// Repo names the repository when no checkout can: `owner/repo`, or
	// `host/owner/repo` off the CLI's default host; set, every command carries it.
	Repo string
	// RetryTransient retries a command once after a 5xx. Only read-only
	// callers set it, because a retried write may already have landed.
	RetryTransient bool
	// Local is a checkout with no origin remote: no CLI runs, and every
	// read answers not found, so every branch reads as never pushed.
	Local bool
}

// At is the same host answering from another checkout of the repo.
func (h Host) At(dir string) Host {
	h.Dir = dir

	return h
}

// Login is who the CLI is signed in as: gh names it login, glab username.
func (h Host) Login(ctx context.Context) (string, error) {
	var user struct {
		Login    string `json:"login"`
		Username string `json:"username"`
	}

	if err := h.decode(ctx, &user, "api", "user"); err != nil {
		return "", err
	}

	login := cmp.Or(user.Login, user.Username)
	if login == "" {
		return "", fmt.Errorf("%s returned no login for the signed-in user", h.Name)
	}

	return login, nil
}

// decodePages runs a `api --paginate` call and reads every page into one
// list. gh merges the pages of an array into one array; glab may print one
// document per page, so every document in the output is read in turn.
func decodePages[T any](ctx context.Context, h Host, path string) ([]T, error) {
	out, err := h.run(ctx, "api", "--paginate", path)
	if err != nil {
		return nil, err
	}

	var all []T

	dec := json.NewDecoder(strings.NewReader(out))

	for {
		var page []T

		err := dec.Decode(&page)
		if errors.Is(err, io.EOF) {
			return all, nil
		}

		if err != nil {
			return nil, fmt.Errorf("parsing %s output: %w", h.Name, err)
		}

		all = append(all, page...)
	}
}

// The three states a request can be in, whichever CLI spelled them.
const (
	Open   = "open"
	Merged = "merged"
	Closed = "closed"
)

// Status normalises a request's state: gh spells them OPEN / MERGED /
// CLOSED, glab opened / merged / closed / locked.
func Status(state string) string {
	switch s := strings.ToLower(state); s {
	case "opened", "locked":
		return Open
	default:
		return s
	}
}

// SameLogin matches a declared identity against a host login, case blind. A
// bare `claude` also matches `claude[bot]`, never the reverse, or a user
// registering the bare name could post as the declared bot.
func SameLogin(declared, login string) bool {
	d, l := strings.ToLower(declared), strings.ToLower(login)
	if d == "" {
		return false
	}

	return d == l || d+"[bot]" == l
}

// glab reports whether the host is GitLab's CLI.
func (h Host) glab() bool { return h.Name == "glab" }

// pick is this host's spelling of a command: gh's or glab's.
func (h Host) pick(gh, glab []string) []string {
	if h.glab() {
		return glab
	}

	return gh
}

// run runs one host CLI command and returns its stdout.
func (h Host) run(ctx context.Context, args ...string) (string, error) {
	out, err := h.runOnce(ctx, args...)
	if err == nil || !h.RetryTransient || !errors.Is(err, ErrTransient) {
		return out, err
	}

	select {
	case <-ctx.Done():
		return "", err
	case <-time.After(RetryPause):
	}

	return h.runOnce(ctx, args...)
}

// RetryPause is the wait before the one retry of a transient failure.
var RetryPause = 2 * time.Second

func (h Host) runOnce(ctx context.Context, args ...string) (string, error) {
	if h.Local {
		return "", &Error{Host: "local", Code: 1, Stderr: "no origin remote", kind: ErrNotFound}
	}

	res, err := shell.Capture(ctx, h.Dir, h.Name, h.named(args)...)

	return h.answer(ctx, res, err)
}

// killedCode is the exit code Go gives a process that a signal ended.
const killedCode = -1

// answer is a finished command's stdout, or why it has none. A kill is
// worded by what ended ctx, since a killed command has no message of its own.
func (h Host) answer(ctx context.Context, res shell.Result, err error) (string, error) {
	killed := err == nil && res.Code == killedCode
	// a command that never started because ctx had ended fails with ctx's error
	refused := err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err())

	switch {
	case killed || refused:
		return "", &NoAnswerError{Host: h.Name, cause: ctx.Err()}
	case err != nil:
		return "", fmt.Errorf("running %s: %w", h.Name, err)
	case res.Code != 0:
		msg := cmp.Or(res.Stderr, res.Stdout, fmt.Sprintf("exit %d", res.Code))

		return "", &Error{Host: h.Name, Code: res.Code, Stderr: msg, kind: classify(msg)}
	}

	return res.Stdout, nil
}

// runInput is runOnce with input on stdin. It is never retried, since a
// write may have landed before it failed.
func (h Host) runInput(ctx context.Context, input string, args ...string) error {
	if h.Local {
		return &Error{Host: "local", Code: 1, Stderr: "no origin remote", kind: ErrNotFound}
	}

	res, err := shell.CaptureInput(ctx, h.Dir, input, h.Name, h.named(args)...)

	_, err = h.answer(ctx, res, err)
	if _, ok := errors.AsType[*NoAnswerError](err); ok && res.Code == killedCode {
		return fmt.Errorf("%w; the write may still have reached the host", err)
	}

	return err
}

// decode runs one host CLI command and reads its JSON stdout into v.
func (h Host) decode(ctx context.Context, v any, args ...string) error {
	out, err := h.run(ctx, args...)
	if err != nil {
		return err
	}

	if err := json.Unmarshal([]byte(out), v); err != nil {
		return fmt.Errorf("parsing %s output: %w", h.Name, err)
	}

	return nil
}

// named puts Repo on args: an api call gets `{owner}`, `{repo}` and
// `:fullpath` filled here, since the CLIs fill them from a checkout; every
// other command takes -R. glab wants an off-host repository as a url.
func (h Host) named(args []string) []string {
	if h.Repo == "" || len(args) == 0 {
		return args
	}

	host, path := "", h.Repo
	if i := strings.Index(path, "/"); i > 0 && strings.Count(path, "/") > 1 && strings.Contains(path[:i], ".") {
		host, path = path[:i], path[i+1:]
	}

	if args[0] != "api" {
		repo := h.Repo
		if host != "" && h.glab() {
			repo = "https://" + h.Repo
		}

		return append(slices.Clone(args), "-R", repo)
	}

	owner, name, _ := strings.Cut(path, "/")
	fill := strings.NewReplacer(
		"{owner}", owner, "{repo}", name,
		":fullpath", url.PathEscape(path), ":id", url.PathEscape(path),
	)

	out := slices.Clone(args)
	for i := 1; i < len(out); i++ {
		out[i] = fill.Replace(out[i])
	}

	if host != "" && !h.glab() {
		out = append(out, "--hostname", host)
	}

	return out
}
