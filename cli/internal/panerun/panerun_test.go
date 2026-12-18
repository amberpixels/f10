package panerun_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/panerun"
)

// fakePanes is a host whose panes are a map from id to output. A pane's
// terminal is "t-" and its id unless reused names another.
type fakePanes struct {
	out    map[string]string
	reused map[string]string
	closed []string
}

func (f *fakePanes) PaneTerminal(_ context.Context, pane string) (string, error) {
	if _, ok := f.out[pane]; !ok {
		return "", nil
	}

	if t, ok := f.reused[pane]; ok {
		return t, nil
	}

	return "t-" + pane, nil
}

func (f *fakePanes) RunPane(context.Context, agentctl.CommandPane) (agentctl.PaneRef, error) {
	return agentctl.PaneRef{ID: "p9", Terminal: "t-p9"}, nil
}

func (f *fakePanes) ReadPane(_ context.Context, pane string, _ int) (string, error) {
	return f.out[pane], nil
}

func (f *fakePanes) ClosePane(_ context.Context, pane string) error {
	delete(f.out, pane)
	f.closed = append(f.closed, pane)

	return nil
}

var here = agentctl.Place{Workspace: "w1", Slot: "w1:p1"}

func saved(t *testing.T, reg panerun.Registry, label, pane string) panerun.Run {
	t.Helper()

	run, err := panerun.NewRun(label, []string{"true"}, t.TempDir(), here)
	if err != nil {
		t.Fatal(err)
	}

	run.Kept.Pane = pane
	if pane != "" {
		run.Terminal = "t-" + pane
	}

	if err := reg.Save(run); err != nil {
		t.Fatal(err)
	}

	return run
}

func finish(t *testing.T, reg panerun.Registry, run panerun.Run, code string) {
	t.Helper()

	if err := os.WriteFile(reg.StatusFile(run.ID), []byte(code+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryKeysLabelsByAgent(t *testing.T) {
	t.Parallel()

	reg := panerun.Registry{Dir: t.TempDir()}
	mine := saved(t, reg, "tests", "w1:p2")

	got, ok, err := reg.Find(here, "tests")
	if err != nil || !ok || got.ID != mine.ID || got.Kept.Pane != "w1:p2" {
		t.Fatalf("Find = %+v, %v, %v", got, ok, err)
	}

	// the same label beside another agent names nothing
	if _, ok, _ := reg.Find(agentctl.Place{Workspace: "w2", Slot: "w2:p1"}, "tests"); ok {
		t.Error("another agent's label was found")
	}

	runs, err := reg.List(here)
	if err != nil || len(runs) != 1 || runs[0].Label != "tests" {
		t.Errorf("List = %+v, %v", runs, err)
	}

	if err := reg.Forget(mine); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := reg.Find(here, "tests"); ok {
		t.Error("a forgotten label was still found")
	}

	if _, err := os.Stat(filepath.Dir(reg.Spec(mine.ID))); !os.IsNotExist(err) {
		t.Errorf("the run's files stayed: %v", err)
	}
}

func TestCheckLabel(t *testing.T) {
	t.Parallel()

	for label, ok := range map[string]bool{"tests": true, "dev-server_2": true, "": false, "Tests": false, "../x": false} {
		if err := panerun.CheckLabel(label); (err == nil) != ok {
			t.Errorf("CheckLabel(%q) = %v", label, err)
		}
	}
}

func TestLineCarriesTheRunIDNotTheLabel(t *testing.T) {
	t.Parallel()

	reg := panerun.Registry{Dir: "/state/panes"}
	run := panerun.Run{ID: "abc123", Label: "server"}

	line := reg.Line("/bin/f10", run)
	if want := "'/bin/f10' pane exec '/state/panes/runs/abc123/spec.json'"; line != want {
		t.Errorf("Line = %q, want %q", line, want)
	}
}

func TestExecRecordsTheExitCode(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		script string
		want   int
	}{
		{"exit 0", 0},
		{"exit 3", 3},
		{"kill -TERM $$", 128 + 15},
	} {
		reg := panerun.Registry{Dir: t.TempDir()}

		run, err := panerun.NewRun("x", []string{"sh", "-c", c.script}, t.TempDir(), here)
		if err != nil {
			t.Fatal(err)
		}

		if err := reg.Save(run); err != nil {
			t.Fatal(err)
		}

		code, err := panerun.Exec(t.Context(), reg.Spec(run.ID), strings.NewReader(""), io.Discard, io.Discard)
		if err != nil || code != c.want {
			t.Errorf("%s: Exec = %d, %v, want %d", c.script, code, err, c.want)
		}

		if got, done, err := reg.Status(run.ID); !done || got != c.want || err != nil {
			t.Errorf("%s: Status = %d, %v, %v", c.script, got, done, err)
		}
	}
}

func TestExecOfAMissingCommandIs127(t *testing.T) {
	t.Parallel()

	reg := panerun.Registry{Dir: t.TempDir()}

	run, _ := panerun.NewRun("x", []string{"/no/such/command"}, t.TempDir(), here)
	if err := reg.Save(run); err != nil {
		t.Fatal(err)
	}

	if code, err := panerun.Exec(
		t.Context(),
		reg.Spec(run.ID),
		nil,
		io.Discard,
		io.Discard,
	); code != 127 ||
		err != nil {
		t.Errorf("Exec = %d, %v, want 127", code, err)
	}
}

func TestWait(t *testing.T) {
	t.Parallel()

	opts := panerun.WaitOpts{Poll: time.Millisecond}

	t.Run("exit code", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "tests", "p2")
		finish(t, reg, run, "2")

		outcome, code, err := panerun.Wait(t.Context(), &fakePanes{out: map[string]string{"p2": ""}}, reg, run, opts)
		if outcome != panerun.Exited || code != 2 || err != nil {
			t.Errorf("Wait = %v, %d, %v", outcome, code, err)
		}
	})

	t.Run("until matches output after the typed line", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "server", "p2")
		panes := &fakePanes{
			out: map[string]string{"p2": "$ f10 pane exec runs/" + run.ID + "/spec.json\nlistening on :3000\n"},
		}

		o := opts
		o.Until = regexp.MustCompile(`listening`)

		if outcome, _, err := panerun.Wait(t.Context(), panes, reg, run, o); outcome != panerun.Ready || err != nil {
			t.Errorf("Wait = %v, %v, want ready", outcome, err)
		}
	})

	t.Run("until never matches the typed line itself", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "server", "p2")
		panes := &fakePanes{out: map[string]string{"p2": "$ f10 pane exec runs/" + run.ID + "/spec.json\nbooting\n"}}

		o := opts
		o.Until = regexp.MustCompile(`spec\.json|pane exec`)
		o.Timeout = 20 * time.Millisecond

		if outcome, _, err := panerun.Wait(t.Context(), panes, reg, run, o); outcome != panerun.TimedOut || err != nil {
			t.Errorf("Wait = %v, %v, want timed out", outcome, err)
		}
	})

	t.Run("pane gone before an exit", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "tests", "p2")

		if _, _, err := panerun.Wait(t.Context(), &fakePanes{out: map[string]string{}}, reg, run, opts); !errors.Is(
			err, panerun.ErrPaneGone) {
			t.Errorf("Wait err = %v, want ErrPaneGone", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "tests", "p2")

		o := opts
		o.Timeout = 10 * time.Millisecond

		outcome, _, err := panerun.Wait(t.Context(), &fakePanes{out: map[string]string{"p2": ""}}, reg, run, o)
		if outcome != panerun.TimedOut || err != nil {
			t.Errorf("Wait = %v, %v, want timed out", outcome, err)
		}
	})
}

func TestRetire(t *testing.T) {
	t.Parallel()

	t.Run("a running command needs replace", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "srv", "p2")
		panes := &fakePanes{out: map[string]string{"p2": ""}}

		if err := panerun.Retire(t.Context(), panes, reg, run, false); !errors.Is(err, panerun.ErrStillRunning) {
			t.Fatalf("Retire = %v, want ErrStillRunning", err)
		}

		if err := panerun.Retire(t.Context(), panes, reg, run, true); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(panes.closed, []string{"p2"}) {
			t.Errorf("closed %v, want p2", panes.closed)
		}

		if _, ok, _ := reg.Find(here, "srv"); ok {
			t.Error("the label stayed")
		}
	})

	t.Run("a finished command's pane closes without replace", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "verify", "p2")
		finish(t, reg, run, "1")
		panes := &fakePanes{out: map[string]string{"p2": ""}}

		if err := panerun.Retire(t.Context(), panes, reg, run, false); err != nil || len(panes.closed) != 1 {
			t.Errorf("Retire = %v, closed %v", err, panes.closed)
		}
	})

	// the user closed the pane and a later split got its id: that pane is
	// someone else's, so it is neither closed nor waited on
	t.Run("a reused pane id is not the run's pane", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "server", "p2")
		panes := &fakePanes{out: map[string]string{"p2": "other output"}, reused: map[string]string{"p2": "t-other"}}

		if err := panerun.Retire(t.Context(), panes, reg, run, false); err != nil || len(panes.closed) != 0 {
			t.Errorf("Retire = %v, closed %v, want the other pane left alone", err, panes.closed)
		}

		run = saved(t, reg, "server", "p2")
		if _, _, err := panerun.Wait(
			t.Context(),
			panes,
			reg,
			run,
			panerun.WaitOpts{Poll: time.Millisecond},
		); !errors.Is(
			err,
			panerun.ErrPaneGone,
		) {
			t.Errorf("Wait err = %v, want ErrPaneGone", err)
		}
	})

	t.Run("a run with no pane yet is forgotten", func(t *testing.T) {
		t.Parallel()

		reg := panerun.Registry{Dir: t.TempDir()}
		run := saved(t, reg, "x", "")

		if err := panerun.Retire(t.Context(), &fakePanes{}, reg, run, false); err != nil {
			t.Error(err)
		}
	})
}

func TestAfter(t *testing.T) {
	t.Parallel()

	if got := panerun.After("old\n$ f10 pane exec runs/id1/spec.json\nnew\n", "id1"); got != "new\n" {
		t.Errorf("After = %q", got)
	}

	if got := panerun.After("all output\n", "id1"); got != "all output\n" {
		t.Errorf("After with the line scrolled away = %q", got)
	}
}
