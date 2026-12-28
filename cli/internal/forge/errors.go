package forge

import (
	"errors"
	"regexp"
	"strings"
)

// The kinds a host failure is classified into; callers test them with
// errors.Is and never read the CLI's words.
var (
	// ErrNotFound is the host saying the issue or request does not exist.
	ErrNotFound = errors.New("not found")
	// ErrUnsupported is a host without the feature asked for, such as
	// GitHub sub-issues or GitLab work items.
	ErrUnsupported = errors.New("not supported by this host")
	// ErrTransient is a 5xx from the host's API: a gateway or server error
	// that may clear on a second try.
	ErrTransient = errors.New("transient host error")
	// ErrMissingLabel is the host refusing a label it does not have, which gh
	// checks before it writes anything.
	ErrMissingLabel = errors.New("the host has no such label")
	// ErrRateLimited is the host refusing a call because too many were made:
	// its primary limit, or a secondary one for calls made too fast.
	ErrRateLimited = errors.New("rate limited by the host")
)

// An Error is a host CLI exiting non-zero. Its text is the CLI's own stderr,
// since that names the cause better than any paraphrase.
type Error struct {
	Host   string // "gh" or "glab"
	Code   int
	Stderr string

	kind error
}

func (e *Error) Error() string { return e.Host + ": " + e.Stderr }

func (e *Error) Unwrap() error { return e.kind }

// notFound lists every phrase either CLI uses for a missing issue or request.
var notFound = []string{
	"Could not resolve to a PullRequest", // gh, a request by number
	"Could not resolve to an Issue",      // gh, an issue by number
	"no pull requests found",             // gh, a request by branch
	"no open merge request",              // glab, a request by branch
	"404 Not Found",                      // glab, by number or path
	"HTTP 404",                           // gh api
}

func classify(stderr string) error {
	if missingLabel.MatchString(stderr) {
		return ErrMissingLabel
	}

	for _, phrase := range notFound {
		if strings.Contains(stderr, phrase) {
			return ErrNotFound
		}
	}

	if rateLimited.MatchString(stderr) {
		return ErrRateLimited
	}

	if serverError.MatchString(stderr) {
		return ErrTransient
	}

	return nil
}

// missingLabel is gh's own wording. glab creates a label it lacks instead.
var missingLabel = regexp.MustCompile(`could not add label: '([^']+)' not found`)

// MissingLabel is the label an ErrMissingLabel names, "" for any other error.
func MissingLabel(err error) string {
	if !errors.Is(err, ErrMissingLabel) {
		return ""
	}

	if m := missingLabel.FindStringSubmatch(err.Error()); m != nil {
		return m[1]
	}

	return ""
}

// serverError is gh's `HTTP 5xx` and glab's `5xx <reason>` status lines.
var serverError = regexp.MustCompile(
	`HTTP 5\d\d\b|\b5\d\d (Bad Gateway|Service Unavailable|Gateway Time-?out|Internal Server Error)`,
)

// rateLimited is both hosts' wording for a limit: GitHub's primary and
// secondary ones, and the 429 either CLI prints.
var rateLimited = regexp.MustCompile(
	`(?i)rate limit (already )?exceeded|secondary rate limit|abuse detection|HTTP 429|\b429 Too Many Requests`,
)
