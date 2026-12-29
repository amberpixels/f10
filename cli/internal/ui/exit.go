package ui

import (
	"fmt"
	"io"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// The exit codes skills, f10 start and docs/cli.md read. A code's meaning
// is per command, so 6 and 7 also mean "drained" and "nothing watched" for
// drive and watch (internal/daemon owns those, as its protocol writes them).
const (
	// ExitUsage is a flag or argument the command cannot read.
	ExitUsage = 2
	// ExitDeclined is a normal "not here" answer the caller acts on, the same
	// code a driver declines with (driver.ExitUnsupported): task children with
	// no parent link, task create with no driver, task comment, rewrite and update with
	// no write, forward with the task in this checkout, finish of someone
	// else's PR, start with no task named, and review round with no next round.
	ExitDeclined = 3
	// ExitAsk is a drive stopped on an ask, which an answer resumes.
	ExitAsk = 4
	// ExitHalted is a drive stopped by any other halt.
	ExitHalted = 5
	// ExitRiders is finish of a bundle whose riders have no --close answer
	// yet: the finish skill asks which the PR delivers and reruns.
	ExitRiders = 7
	// ExitPending is pr checks on a head whose checks are still running, the
	// code gh pr checks uses; red is 1.
	ExitPending = 8
	// ExitChoices is finish asking before it changes anything, for the
	// self-close question or several choices at once. The finish skill asks
	// them all in one question and reruns with every answer. start no longer
	// exits 9 (daemon.ExitRefreshPending, kept reserved).
	ExitChoices = 9
	// ExitSignOffs is finish of work somebody still has to accept: the
	// message names each task and its person. --ignore-signoffs answers it.
	ExitSignOffs = 10
)

// prefix opens every message with the CLI's name, read at call time because
// main sets the edition after package-level values are built.
func prefix() string { return edition.CLI() + ": " }

// Exit ends the command with code and a message carrying the CLI's prefix.
func Exit(code int, format string, args ...any) cli.ExitCoder {
	return cli.Exit(prefix()+fmt.Sprintf(format, args...), code)
}

// Refuse turns the arguments or the request down with an ExitUsage or
// ExitDeclined exit. The message says what is wrong, and a `fix:` line names
// what to run or pass instead, so the caller never has to guess.
func Refuse(code int, fix, format string, args ...any) cli.ExitCoder {
	return cli.Exit(prefix()+fmt.Sprintf(format, args...)+"\nfix: "+fix, code)
}

// Prefixed is msg as every message opens: "f10: <msg>" under the default edition.
func Prefixed(msg string) string { return prefix() + msg }

// Warnf writes one warning line carrying the CLI's prefix.
func Warnf(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, prefix()+format+"\n", args...)
}
