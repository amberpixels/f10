package task_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	taskcmd "github.com/amberpixels/f10/cli/internal/command/task"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/tasksize"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// The size is recorded whatever becomes of the properties sent with it, and
// their refusal is still the command's own end.
func TestUpdateKeepsTheSizeOfARefusedUpdate(t *testing.T) {
	for name, c := range map[string]struct{ update, flag, value string }{
		"declined":          {"exit 3", "--priority", "high"},
		"milestone refused": {`case "$*" in *--milestone*) echo no >&2; exit 1 ;; esac`, "--milestone", "v2"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(ledger.PathEnv, t.TempDir()+"/f10.db")
			testkit.InitRepo(t, dir, "main").Commit("2026-12-01T10:00:00Z", "README.md", "hi\n", "init")

			write := func(path, text string, mode os.FileMode) {
				if err := os.MkdirAll(dir+"/.f10/instructions", 0o750); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(dir+"/.f10/"+path, []byte(text), mode); err != nil {
					t.Fatal(err)
				}
			}

			write("instructions/project.md", "---\ntracker:\n  kind: notion\n  id: FT-###\n---\n", 0o600)
			write("driver", "#!/bin/sh\ncase \"$1\" in\nread) printf '# A\\n\\nText\\n' ;;\nupdate) "+c.update+
				" ;;\n*) exit 3 ;;\nesac\n", 0o700)
			t.Chdir(dir)

			cmd := taskcmd.Command()

			var out bytes.Buffer
			cmd.Writer, cmd.ErrWriter = &out, &out
			// the default ends the process on an exit code
			cmd.ExitErrHandler = func(context.Context, *cli.Command, error) {}

			err := cmd.Run(t.Context(), []string{
				"task", "update", "FT-7", c.flag, c.value, "--size", "large", "--size-by", "capture",
			})
			if err == nil {
				t.Error("the refused property ended well")
			}

			project := ledger.Where(t.Context(), dir).Project
			if row := tasksize.Read(t.Context(), project, "FT-7")["FT-7"]; row.Size != "large" {
				t.Errorf("recorded %+v, printed %s", row, strings.TrimSpace(out.String()))
			}
		})
	}
}
