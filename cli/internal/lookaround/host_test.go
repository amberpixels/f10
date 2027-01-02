package lookaround

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// hostScript answers each host call by the first key its command line
// holds, and counts the calls.
func hostScript(t *testing.T, answers map[string]string) *[]string {
	t.Helper()

	var (
		mu    sync.Mutex
		calls []string
	)

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		line := name + " " + strings.Join(args, " ")

		mu.Lock()
		calls = append(calls, line)
		mu.Unlock()

		for key, out := range answers {
			if strings.Contains(line, key) {
				if rest, failed := strings.CutPrefix(out, "FAIL "); failed {
					return shell.Result{Code: 1, Stderr: rest}, nil
				}

				return shell.Result{Stdout: out}, nil
			}
		}

		t.Errorf("unscripted call: %s", line)

		return shell.Result{Code: 1}, nil
	})

	return &calls
}

func hostAnswers(open string) map[string]string {
	return map[string]string{
		"is:open --json number,title":             open,
		"is:open --json number,statusCheckRollup": `[]`,
		"is:open --json number,mergeable":         `[]`,
		"is:merged merged:>=2026-10-16T00:00:00Z --json number,title": `[{"number":4,"state":"MERGED",
			"headRefName":"FT-4/x","title":"FT-4: x","mergedAt":"2026-10-20T00:00:00Z"}]`,
		"is:merged merged:>=2026-10-16T00:00:00Z --json number,statusCheckRollup": `[]`,
		"branches?per_page=100": `[{"name":"main"}]`,
		// no default branch read, so nothing is asked about other branches
		"repo view": "FAIL not asked",
		"pullRequest(number:": `{"data":{"repository":{
			"p7":{"commits":{"totalCount":1,"nodes":[{"commit":{"oid":"c1","message":"x\n\nTask: FT-9",
			  "authoredDate":"2026-10-19T00:00:00Z","author":{"email":"a@example.com"},"parents":{"totalCount":1}}}]}},
			"p8":{"commits":{"totalCount":0,"nodes":[]}}}}}`,
	}
}

const openPulls = `[{"number":5,"state":"OPEN","headRefName":"FT-5/x","title":"FT-5: x"},
	{"number":6,"state":"OPEN","headRefName":"FT-6/y","title":"FT-6: y"},
	{"number":7,"state":"OPEN","headRefName":"patch-1","title":"a fix"},
	{"number":8,"state":"OPEN","headRefName":"patch-2","title":"another"}]`

// The host source reads the commits of the requests no task is named for
// in one call, and the remote reviews of the open ones in one. A merged
// request's branch is read off one listing, and the requests merged into
// other branches come in one call, whatever their age.
func TestCollectHostBatchesItsReads(t *testing.T) {
	answers := hostAnswers(openPulls)
	answers["--search -base:main"] = `[{"number":3,"state":"MERGED","headRefName":"FT-3/z","baseRefName":"FT-5/x",
		"title":"FT-3: z","mergedAt":"2026-09-01T00:00:00Z"}]`
	calls := hostScript(t, answers)

	var asked []int

	in := Inputs{
		Prefix: "FT", Since: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), Host: &forge.Host{Name: "gh"},
		RemoteOpen: func(_ context.Context, numbers []int) (map[int]bool, map[int]error) {
			asked = numbers

			return map[int]bool{6: true}, map[int]error{8: errors.New("HTTP 502")}
		},
	}

	prs, def, notes, err := collectHost(t.Context(), in, "main")
	if err != nil || len(prs) != 6 || def != "main" {
		t.Fatalf("prs = %+v, default %q, %v", prs, def, err)
	}

	if last := prs[5]; last.Number != 3 || last.Base != "FT-5/x" || last.Status != forge.Merged {
		t.Errorf("the request merged into another branch before the window is not read: %+v", last)
	}

	if !reflect.DeepEqual(asked, []int{5, 6, 7, 8}) {
		t.Errorf("remote reviews asked for %v, want every open request at once", asked)
	}

	if prs[0].RemoteOpen || !prs[1].RemoteOpen || prs[3].RemoteOpen {
		t.Errorf(
			"remote open = %v %v %v, want request 6 alone",
			prs[0].RemoteOpen,
			prs[1].RemoteOpen,
			prs[3].RemoteOpen,
		)
	}

	if len(prs[2].Commits) != 1 || len(prs[2].Trailers) != 1 ||
		!reflect.DeepEqual(prs[2].Trailers[0].Tasks, []string{"FT-9"}) {
		t.Errorf("request 7 lost its commits or trailer: %+v", prs[2])
	}

	if prs[0].Commits != nil || prs[4].HeadExists == nil || *prs[4].HeadExists {
		t.Errorf("a named request read commits, or the merged one's branch is unread: %+v, %+v", prs[0], prs[4])
	}

	if want := []string{"#8: remote review not read: HTTP 502"}; !reflect.DeepEqual(notes, want) {
		t.Errorf("notes = %q, want %q", notes, want)
	}

	if len(*calls) != 8 {
		t.Errorf("%d host calls, want 8: none per request:\n%s", len(*calls), strings.Join(*calls, "\n"))
	}
}

// One failure that took every open request's review is one note.
func TestCollectHostNotesAFailedBatchOnce(t *testing.T) {
	hostScript(t, hostAnswers(openPulls))

	in := Inputs{
		Prefix: "FT", Since: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), Host: &forge.Host{Name: "gh"},
		RemoteOpen: func(_ context.Context, numbers []int) (map[int]bool, map[int]error) {
			errs := map[int]error{}
			for _, n := range numbers {
				errs[n] = errors.New("HTTP 502")
			}

			return nil, errs
		},
	}

	_, _, notes, err := collectHost(t.Context(), in, "")
	if want := []string{
		"#5, #6, #7, #8: remote review not read: HTTP 502",
	}; err != nil ||
		!reflect.DeepEqual(notes, want) {
		t.Errorf("notes = %q, %v, want %q", notes, err, want)
	}
}

// Two failures over four requests are two notes, each naming its own.
func TestFailedNotesGroupByError(t *testing.T) {
	t.Parallel()

	slow, refused := errors.New("gh did not answer in time"), errors.New("HTTP 502")
	errs := map[int]error{5: slow, 6: refused, 7: slow, 8: refused}

	got := failedNotes(Inputs{Host: &forge.Host{Name: "gh"}}, []int{5, 6, 7, 8, 9}, errs, "commits not read")
	if want := []string{
		"#5, #7: commits not read: gh did not answer in time", "#6, #8: commits not read: HTTP 502",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("notes = %q, want %q", got, want)
	}
}

// A failed commits batch is one note naming its requests.
func TestCollectHostNotesFailedCommitsOnce(t *testing.T) {
	answers := hostAnswers(openPulls)
	answers["pullRequest(number:"] = "FAIL HTTP 502"
	hostScript(t, answers)

	in := Inputs{Prefix: "FT", Since: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), Host: &forge.Host{Name: "gh"}}

	_, _, notes, err := collectHost(t.Context(), in, "")
	if err != nil || len(notes) != 1 || !strings.HasPrefix(notes[0], "#7, #8: commits not read: ") {
		t.Errorf("notes = %q, %v", notes, err)
	}
}

// With nothing merged the branch listing is dropped, its failure with it.
func TestCollectHostDropsTheBranchesWhenNothingMerged(t *testing.T) {
	answers := hostAnswers(`[{"number":5,"state":"OPEN","headRefName":"FT-5/x","title":"FT-5: x"}]`)
	answers["is:merged merged:>=2026-10-16T00:00:00Z --json number,title"] = `[]`
	answers["branches?per_page=100"] = "FAIL HTTP 502"
	hostScript(t, answers)

	in := Inputs{Prefix: "FT", Since: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), Host: &forge.Host{Name: "gh"}}

	prs, _, notes, err := collectHost(t.Context(), in, "")
	if err != nil || len(prs) != 1 || len(notes) != 0 {
		t.Errorf("prs %d, notes %q, %v", len(prs), notes, err)
	}
}

// The sources keep their order whichever collector finishes first, and run
// at the same time: the tracker here ends only once the local one started.
func TestCollectKeepsTheSourceOrder(t *testing.T) {
	localStarted := make(chan struct{})

	var once sync.Once

	seam.Swap(t, &shell.Capture, func(context.Context, string, string, ...string) (shell.Result, error) {
		return shell.Result{Code: 1}, nil
	})
	seam.Swap(t, &gitx.Exec, func(context.Context, string, ...string) (string, error) {
		once.Do(func() { close(localStarted) })

		return "", errors.New("no repository")
	})

	in := Inputs{
		HostError: "not signed in",
		Tasks: func(context.Context) ([]Task, error) {
			select {
			case <-localStarted:
			case <-time.After(5 * time.Second):
				return nil, errors.New("the local source never ran beside the tracker")
			}

			return []Task{{ID: "FT-1"}}, nil
		},
		Local: &LocalInputs{Main: t.TempDir(), StateDir: t.TempDir()},
	}

	f := Collect(t.Context(), in)

	var names []string
	for _, s := range f.Sources {
		names = append(names, s.Name)
	}

	if want := []string{SourceHost, SourceTracker, SourceLocal}; !reflect.DeepEqual(names, want) {
		t.Errorf("sources = %v, want %v", names, want)
	}

	if f.Sources[0].Error != "not signed in" || !f.Sources[1].OK || len(f.Tasks) != 1 {
		t.Errorf("sources = %+v", f.Sources)
	}
}
