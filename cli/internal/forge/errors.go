package forge

import (
	"context"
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
	// ErrMissingValue is glab refusing a milestone or a user it cannot find,
	// which it checks before it writes anything.
	ErrMissingValue = errors.New("the host has no such milestone or user")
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

// A NoAnswerError is a host CLI ended before it finished. It unwraps to the
// context's error, or to nothing when something else killed the command.
type NoAnswerError struct {
	Host string // "gh" or "glab"

	cause error
}

func (e *NoAnswerError) Error() string {
	switch {
	case errors.Is(e.cause, context.DeadlineExceeded):
		return e.Host + " did not answer in time"
	case e.cause != nil:
		return e.Host + " was stopped before it answered"
	default:
		return e.Host + " was ended by the system before it answered"
	}
}

func (e *NoAnswerError) Unwrap() error { return e.cause }

// JoinOnce is errors.Join with each text kept once, for calls made together
// that fail for one reason.
func JoinOnce(errs ...error) error {
	seen := map[string]bool{}

	var kept []error

	for _, err := range errs {
		if err != nil && !seen[err.Error()] {
			seen[err.Error()] = true
			kept = append(kept, err)
		}
	}

	return errors.Join(kept...)
}

// notFound lists every phrase either CLI uses for a missing issue or request.
var notFound = []string{
	"Could not resolve to a PullRequest", // gh, a request by number
	"Could not resolve to an Issue",      // gh, an issue by number
	// a newer gh, whose `issue view` answers for either
	"Could not resolve to an issue or pull request",
	"no pull requests found", // gh, a request by branch
	"no open merge request",  // glab, a request by branch
	"404 Not Found",          // glab, by number or path
	"HTTP 404",               // gh api
}

func classify(stderr string) error {
	if missingLabel.MatchString(stderr) {
		return ErrMissingLabel
	}

	if missingValue.MatchString(stderr) {
		return ErrMissingValue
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

// missingValue is glab's wording for a milestone or an assignee it looked up
// and did not find.
var missingValue = regexp.MustCompile(`failed to find (milestone by title|user by name): `)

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
