package facts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/storage"
)

func filesLayout(t *testing.T, frontmatter string) *layout.Layout {
	t.Helper()

	lay := &layout.Layout{
		Project:      "winkle",
		CheckoutRoot: "/code/winkle.WIN-3",
		MainRoot:     "/code/winkle",
		StorageRoot:  storage.InRepo("/code/winkle"),
	}
	if frontmatter != "" {
		lay.Layers = []layout.Layer{{Label: "main", Dir: dirWithProjectMD(t, "---\n"+frontmatter+"\n---\n")}}
	}

	return lay
}

func TestBuildFilesTracker(t *testing.T) {
	t.Parallel()

	noCLI := &probe.Probes{CLI: probe.Signal{Value: "none", Evidence: "no origin remote"}}

	for _, tc := range []struct {
		name, frontmatter string
		pb                *probe.Probes
		kind              TrackerKind
		dir, finished     string
	}{
		{"no host CLI derives files", "", noCLI, TrackerFiles, "/code/winkle/.f10/tasks", FilesClosed},
		{"a local-path remote derives files too", "", &probe.Probes{RemoteURL: "/srv/winkle.git", CLI: probe.Signal{Value: "none"}}, TrackerFiles, "/code/winkle/.f10/tasks", FilesClosed},
		{"gh keeps the host's issues", "", &probe.Probes{CLI: probe.Signal{Value: "gh"}}, TrackerGitHub, "", ""},
		{"a declared kind wins over the default", "tracker: {kind: jira, id: WIN-###}", noCLI, TrackerJira, "", ""},
		{"a declared dir is relative to the main checkout", "tracker: {kind: files, dir: tasks}", noCLI, TrackerFiles, "/code/winkle/tasks", FilesClosed},
		{"a declared finished word wins", "tracker: {kind: files, status: {finished: done}}", noCLI, TrackerFiles, "/code/winkle/.f10/tasks", "done"},
		{"an absolute dir is taken as written", "tracker: {kind: files, dir: /srv/tasks}", noCLI, TrackerFiles, "/srv/tasks", FilesClosed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			eff := Build(filesLayout(t, tc.frontmatter), tc.pb, "")
			if len(eff.ErrorProblems()) > 0 {
				t.Fatalf("problems: %+v", eff.ErrorProblems())
			}

			if eff.TrackerKind != tc.kind || eff.TasksDir != filepath.FromSlash(tc.dir) ||
				eff.TrackerStatus["finished"] != tc.finished {
				t.Errorf("kind %q, dir %q, finished %q; want %q, %q, %q",
					eff.TrackerKind, eff.TasksDir, eff.TrackerStatus["finished"], tc.kind, tc.dir, tc.finished)
			}
		})
	}
}

func TestCheckTrackerDir(t *testing.T) {
	t.Parallel()

	for frontmatter, want := range map[string]string{
		"tracker: {kind: github, dir: tasks}": "only a files tracker",
		"tracker: {dir: tasks}":               "only a files tracker",
		"tracker: {kind: files, dir: ../up}":  "leaves the checkout",
		"tracker: {kind: files, dir: tasks}":  "",
	} {
		eff := Build(filesLayout(t, frontmatter), &probe.Probes{CLI: probe.Signal{Value: "none"}}, "")

		var msgs []string
		for _, p := range eff.ErrorProblems() {
			msgs = append(msgs, p.Message)
		}

		got := strings.Join(msgs, "; ")

		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: problems %q, want %q", frontmatter, got, want)
		}
	}
}

// A driver kept without a declared kind still answers: the files default,
// and its closed finished word, stay off.
func TestBuildDriverKeepsTheDerivedKindOff(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	lay := &layout.Layout{Project: "winkle", CheckoutRoot: root, StorageRoot: storage.InRepo(root)}

	if err := os.MkdirAll(lay.StorageRoot.Path(), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(lay.StorageRoot.Driver(), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	eff := Build(lay, &probe.Probes{CLI: probe.Signal{Value: "none"}}, "")
	if eff.TrackerKind != "" || eff.TrackerStatus["finished"] != "" {
		t.Errorf("kind %q, finished %q; want neither", eff.TrackerKind, eff.TrackerStatus["finished"])
	}
}
