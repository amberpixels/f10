package explain_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	explaincmd "github.com/amberpixels/f10/cli/internal/command/explain"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/ui"
)

func run(t *testing.T, args ...string) error {
	t.Helper()

	root := &cli.Command{
		Name:     "f10",
		Commands: []*cli.Command{explaincmd.Command()},
		// the exit code is the assertion, so it must not end the test binary
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
	}

	return root.Run(t.Context(), append([]string{"f10", "explain"}, args...))
}

func exitCode(err error) int {
	if ec, ok := errors.AsType[cli.ExitCoder](err); ok {
		return ec.ExitCode()
	}

	return -1
}

// Outside Herdr the open declines, so the paced mode falls back to chat.
func TestOpenOutsideHerdrDeclines(t *testing.T) {
	t.Setenv("HERDR_ENV", "")

	draft := filepath.Join(t.TempDir(), "FT-1.draft.md")
	if err := os.WriteFile(draft, []byte("## 1\n\nbeat\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code := exitCode(run(t, "open", draft)); code != ui.ExitDeclined {
		t.Fatalf("exit %d, want %d", code, ui.ExitDeclined)
	}
}

func TestOpenRefusesANonDraft(t *testing.T) {
	t.Parallel()

	record := filepath.Join(t.TempDir(), "FT-1.md")
	if err := os.WriteFile(record, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code := exitCode(run(t, "open", record)); code != ui.ExitUsage {
		t.Fatalf("exit %d, want %d", code, ui.ExitUsage)
	}
}

// A host without side panes says so instead of failing inside its CLI.
func TestOpenOnAHostWithoutSidePanesDeclines(t *testing.T) {
	testkit.UseAgents(t)

	draft := filepath.Join(t.TempDir(), "FT-1.draft.md")
	if err := os.WriteFile(draft, []byte("## 1\n\nbeat\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := run(t, "open", draft)
	if code := exitCode(err); code != ui.ExitDeclined || !strings.Contains(err.Error(), "memory has no side panes") {
		t.Fatalf("exit %d (%v), want %d naming the missing side panes", code, err, ui.ExitDeclined)
	}
}
