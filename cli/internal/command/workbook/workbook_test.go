package workbook

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

// A flow word the project does not declare is refused here, with the
// declared flows named, where it used to be printed into the start line.
func TestWorkbookRefusesAnUndeclaredFlow(t *testing.T) {
	testkit.IsolateEnv(t)

	repo := testkit.MkRepo(t)
	md := filepath.Join(repo, ".f10", "instructions", "project.md")

	if err := os.MkdirAll(filepath.Dir(md), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		md,
		[]byte("---\nflows:\n  default: implement pr\n  prose: implement\n---\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	t.Chdir(repo)

	run := func(args ...string) (string, error) {
		var out bytes.Buffer

		app := &cli.Command{
			Name: "f10", Writer: &out, ErrWriter: io.Discard, Commands: []*cli.Command{Command()},
			ExitErrHandler: func(context.Context, *cli.Command, error) {},
		}

		err := app.Run(t.Context(), append([]string{"f10", "workbook"}, args...))

		return out.String(), err
	}

	if _, err := run("ship", "--task", "FT-1", "--flow", "bug"); err == nil || !strings.Contains(err.Error(), "bug") {
		t.Errorf("an undeclared flow: err = %v, want a refusal naming it", err)
	}

	if out, err := run("ship", "--task", "FT-1", "--flow", "prose"); err != nil ||
		!strings.Contains(out, "flow next --start prose") {
		t.Errorf("a declared flow: %v\n%s", err, out)
	}
}
