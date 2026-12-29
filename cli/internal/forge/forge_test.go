package forge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// script answers each command line, name and args joined, from a map.
func script(t *testing.T, answers map[string]string) {
	t.Helper()

	ForgetVersions()
	t.Cleanup(ForgetVersions)

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		key := name + " " + strings.Join(args, " ")

		out, ok := answers[key]
		if !ok && key == "gh --version" {
			// too old for issue types until a test says otherwise
			return shell.Result{Stdout: "gh version 2.93.0 (2026-05-20)\n"}, nil
		}

		if !ok {
			t.Fatalf("unscripted call: %q", key)
		}

		if rest, failed := strings.CutPrefix(out, "FAIL "); failed {
			return shell.Result{Code: 1, Stderr: rest}, nil
		}

		return shell.Result{Stdout: out}, nil
	})
}

func TestStatus(t *testing.T) {
	for in, want := range map[string]string{
		"OPEN": Open, "opened": Open, "locked": Open, "MERGED": Merged, "closed": Closed, "": "",
	} {
		if got := Status(in); got != want {
			t.Errorf("Status(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSameLogin(t *testing.T) {
	for _, c := range []struct {
		declared, login string
		want            bool
	}{
		{"claude", "Claude", true}, {"claude", "claude[bot]", true}, {"claude[bot]", "claude", false}, {"", "x", false},
	} {
		if got := SameLogin(c.declared, c.login); got != c.want {
			t.Errorf("SameLogin(%q, %q) = %v", c.declared, c.login, got)
		}
	}
}

// glab prints one document per page; every page is read.
func TestDecodePagesReadsEveryDocument(t *testing.T) {
	script(t, map[string]string{"glab api --paginate x": "[1,2]\n[3]\n"})

	got, err := decodePages[int](t.Context(), Host{Name: "glab"}, "x")
	if err != nil || len(got) != 3 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestPullCommitsKeepsTheMessage(t *testing.T) {
	script(t, map[string]string{
		"gh api --paginate repos/{owner}/{repo}/pulls/7/commits?per_page=100": `[{"sha":"a1",
		  "commit":{"message":"Guard the list\n\nTask: GH-12\nStep: implement\n","author":{"date":"2026-10-14T09:00:00Z"}}}]`,
	})

	got, err := Host{Name: "gh"}.PullCommits(t.Context(), 7)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}

	if got[0].Subject != "Guard the list" || !strings.Contains(got[0].Message, "Task: GH-12") {
		t.Errorf("commit = %+v", got[0])
	}
}

func TestPullReadsTheBoardFields(t *testing.T) {
	p := pull{
		Number: 3, State: "OPEN", HeadRefName: "FT-1/x", Mergeable: "MERGEABLE", MergeStateStatus: "BLOCKED",
		ReviewDecision: "CHANGES_REQUESTED",
	}
	p.StatusCheckRollup = append(p.StatusCheckRollup,
		struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			State      string `json:"state"`
		}{Status: "COMPLETED", Conclusion: "SUCCESS"},
		struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			State      string `json:"state"`
		}{Status: "IN_PROGRESS"},
	)

	got := p.pr()
	if got.Status != Open || got.Mergeable != Blocked || got.Decision != ChangesRequested || got.Checks != Pending {
		t.Errorf("pr = %+v", got)
	}

	p.StatusCheckRollup[1].Status, p.StatusCheckRollup[1].Conclusion = "COMPLETED", "FAILURE"
	if got := p.pr(); got.Checks != Red {
		t.Errorf("checks = %q, want red", got.Checks)
	}

	gl := pull{IID: 4, State: "merged", DetailedMergeStatus: "conflict", MergedAtGL: time.Now()}
	gl.Pipeline = &struct {
		Status string `json:"status"`
	}{Status: "success"}

	if got := gl.pr(); got.Number != 4 || got.Status != Merged || got.Mergeable != Conflicts || got.Checks != Green {
		t.Errorf("mr = %+v", got)
	}
}

// Behind is a host refusing to merge until the branch holds its target, told
// apart from a request blocked on reviews or checks.
func TestMergeableBehind(t *testing.T) {
	for _, c := range []struct{ gh, ghState, gl, want string }{
		{gh: "MERGEABLE", ghState: "BEHIND", want: Behind},
		{gh: "MERGEABLE", ghState: "BLOCKED", want: Blocked},
		{gh: "MERGEABLE", ghState: "CLEAN", want: Clean},
		{gh: "CONFLICTING", ghState: "DIRTY", want: Conflicts},
		{gl: "need_rebase", want: Behind},
		{gl: "conflict", want: Conflicts},
	} {
		if got := mergeable(c.gh, c.ghState, c.gl); got != c.want {
			t.Errorf("mergeable(%q, %q, %q) = %q, want %q", c.gh, c.ghState, c.gl, got, c.want)
		}
	}
}

// PullsSince is open requests unbounded and merged ones since the window,
// each list read in parts joined by number.
func TestPullsSince(t *testing.T) {
	since := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	list := func(q, fields string) string {
		return "gh pr list --state all --search " + q + " --json " + fields + " --limit 1000"
	}

	const merged = "is:merged merged:>=2026-10-16T00:00:00Z"

	answers := func() map[string]string {
		return map[string]string{
			list("is:open", boardLightFields): `[{"number":5,"state":"OPEN","headRefName":"FT-5/x"},{"number":6,"state":"OPEN"}]`,
			// 6 changed between the calls, so the other parts lack it
			list("is:open", boardCheckFields): `[{"number":5,"statusCheckRollup":[{"conclusion":"FAILURE","status":"COMPLETED"}]}]`,
			list("is:open", boardMergeFields): `[{"number":5,"mergeable":"CONFLICTING"}]`,
			list(merged, boardLightFields):    `[{"number":4,"state":"MERGED","mergedAt":"2026-10-20T00:00:00Z"}]`,
			list(merged, boardCheckFields):    `[{"number":4,"statusCheckRollup":[{"conclusion":"SUCCESS","status":"COMPLETED"}]}]`,
		}
	}

	script(t, answers())

	got, err := Host{Name: "gh"}.PullsSince(t.Context(), since)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}

	if p := got[0]; p.Number != 5 || p.Head != "FT-5/x" || p.Checks != Red || p.Mergeable != Conflicts {
		t.Errorf("the open request lost a part: %+v", p)
	}

	if p := got[1]; p.Number != 6 || p.Checks != "" || p.Mergeable != "" {
		t.Errorf("a request missing from a part should keep the field empty: %+v", p)
	}

	if p := got[2]; p.Status != Merged || p.Checks != Green {
		t.Errorf("the merged request lost a part: %+v", p)
	}

	for key := range answers() {
		failing := answers()
		failing[key] = "FAIL no network"

		script(t, failing)

		if _, err := (Host{Name: "gh"}).PullsSince(t.Context(), since); err == nil {
			t.Errorf("a failed part should fail the read: %s", key)
		}
	}
}

// The two GitLab lists run at once and keep only what merged in the window.
func TestPullsSinceGitLab(t *testing.T) {
	since := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)

	script(t, map[string]string{
		"glab api --paginate projects/:fullpath/merge_requests?per_page=100&state=opened": `[{"iid":5,"state":"opened"}]`,
		"glab api --paginate projects/:fullpath/merge_requests?per_page=100&state=merged&updated_after=2026-10-16T00%3A00%3A00Z": `[{"iid":4,"state":"merged","merged_at":"2026-10-20T00:00:00Z"},
			{"iid":3,"state":"merged","merged_at":"2026-10-01T00:00:00Z"}]`,
	})

	got, err := Host{Name: "glab"}.PullsSince(t.Context(), since)
	if err != nil || len(got) != 2 || got[0].Number != 5 || got[1].Number != 4 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// A host naming its repository outright carries it on every command: -R
// on a noun command, the placeholders filled on an api call, and nothing
// at all once Repo is empty.
func TestRunNamesTheRepository(t *testing.T) {
	var got []string

	seam.Swap(t, &shell.Capture, func(_ context.Context, _, name string, args ...string) (shell.Result, error) {
		got = append(got, name+" "+strings.Join(args, " "))

		return shell.Result{Stdout: "[]"}, nil
	})

	ctx := context.Background()

	for _, c := range []struct {
		host Host
		args []string
		want string
	}{
		{
			Host{Name: "gh", Repo: "acme/widgets"},
			[]string{"pr", "list", "--search", "is:open"},
			"gh pr list --search is:open -R acme/widgets",
		},
		{
			Host{Name: "gh", Repo: "acme/widgets"},
			[]string{"api", "repos/{owner}/{repo}/branches/x"},
			"gh api repos/acme/widgets/branches/x",
		},
		{
			Host{Name: "gh", Repo: "acme/widgets"},
			[]string{"api", "graphql", "-F", "owner={owner}", "-F", "name={repo}"},
			"gh api graphql -F owner=acme -F name=widgets",
		},
		{
			Host{Name: "gh", Repo: "ghe.example.com/acme/widgets"},
			[]string{"issue", "list"},
			"gh issue list -R ghe.example.com/acme/widgets",
		},
		{
			Host{Name: "gh", Repo: "ghe.example.com/acme/widgets"},
			[]string{"api", "repos/{owner}/{repo}/branches/x"},
			"gh api repos/acme/widgets/branches/x --hostname ghe.example.com",
		},
		{
			Host{Name: "glab", Repo: "acme/sub/widgets"},
			[]string{"api", "projects/:fullpath/merge_requests?state=opened"},
			"glab api projects/acme%2Fsub%2Fwidgets/merge_requests?state=opened",
		},
		{
			Host{Name: "glab", Repo: "git.example.com/acme/widgets"},
			[]string{"mr", "list"},
			"glab mr list -R https://git.example.com/acme/widgets",
		},
		{
			Host{Name: "gh", Dir: "/code/widgets"},
			[]string{"api", "repos/{owner}/{repo}/branches/x"},
			"gh api repos/{owner}/{repo}/branches/x",
		},
	} {
		got = nil

		if _, err := c.host.run(ctx, c.args...); err != nil {
			t.Fatal(err)
		}

		if len(got) != 1 || got[0] != c.want {
			t.Errorf("Run(%v) ran %q, want %q", c.args, got, c.want)
		}
	}
}

// Both hosts' commit APIs name the author's email beside the message.
func TestPullCommitsKeepTheEmail(t *testing.T) {
	script(t, map[string]string{
		"gh api --paginate repos/{owner}/{repo}/pulls/7/commits?per_page=100": `[{"sha":"a1","commit":{"message":"x",` +
			`"author":{"email":"ann@acme.example","date":"2026-10-20T10:00:00Z"}}}]`,
		"glab api --paginate projects/:fullpath/merge_requests/7/commits?per_page=100": `[{"id":"b2","title":"y",` +
			`"message":"y","author_email":"bob@acme.example","authored_date":"2026-10-20T10:00:00Z"}]`,
	})

	for _, c := range []struct{ name, email string }{{"gh", "ann@acme.example"}, {"glab", "bob@acme.example"}} {
		commits, err := Host{Name: c.name, Dir: "/code/widgets"}.PullCommits(context.Background(), 7)
		if err != nil || len(commits) != 1 || commits[0].Email != c.email {
			t.Errorf("%s: commits = %+v, %v, want one by %s", c.name, commits, err, c.email)
		}
	}
}

// The request deciding a head is an open one when any is, else the newest:
// an older open request outranks a newer merged one.
func TestDeciding(t *testing.T) {
	merged := PR{Number: 5, Status: Merged}
	open := PR{Number: 3, Status: Open}
	closed := PR{Number: 2, Status: Closed}

	for _, tc := range []struct {
		name string
		prs  []PR
		want int
		ok   bool
	}{
		{name: "none"},
		{name: "one", prs: []PR{merged}, want: 5, ok: true},
		{name: "older open behind newer merged", prs: []PR{merged, open, closed}, want: 3, ok: true},
		{name: "none open", prs: []PR{merged, closed}, want: 5, ok: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Deciding(tc.prs)
			if ok != tc.ok || got.Number != tc.want {
				t.Errorf("Deciding = %d, %v; want %d, %v", got.Number, ok, tc.want, tc.ok)
			}
		})
	}
}

// Both hosts list a branch's requests in any state, newest first, with the
// head sha the janitor compares the branch's tip to.
// BranchPR picks by head and reads the pick by number: glab mr view by
// branch finds only an open MR, so a merged one would read as missing.
func TestBranchPRReadsAMergedMRByNumber(t *testing.T) {
	script(t, map[string]string{
		"glab api --paginate projects/:fullpath/merge_requests?per_page=100&source_branch=GH-1&state=all": `[
		  {"iid":7,"state":"merged","source_branch":"GH-1","sha":"def","created_at":"2026-10-05T00:00:00Z"}]`,
		"glab mr view 7 -F json": `{"iid":7,"state":"merged","web_url":"https://gl/mr/7","squash_commit_sha":"m3rge"}`,
		"glab api --paginate projects/:fullpath/merge_requests?per_page=100&source_branch=GH-2&state=all": `[]`,
	})

	h := Host{Name: "glab"}

	p, err := h.BranchPR(t.Context(), "GH-1")
	if err != nil || p.Status != Merged || p.Landed != "m3rge" {
		t.Errorf("merged MR = %+v, %v", p, err)
	}

	if _, err := h.BranchPR(t.Context(), "GH-2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no MR: err = %v, want ErrNotFound", err)
	}
}

func TestPullsByHead(t *testing.T) {
	script(t, map[string]string{
		"gh pr list --head GH-1 --state all --json " + HeadFields + " --limit 100": `[
		  {"number":3,"state":"CLOSED","headRefName":"GH-1","headRefOid":"old","createdAt":"2026-10-01T00:00:00Z"},
		  {"number":5,"state":"MERGED","headRefName":"GH-1","headRefOid":"abc","createdAt":"2026-10-05T00:00:00Z"}]`,
		"glab api --paginate projects/:fullpath/merge_requests?per_page=100&source_branch=GH-1&state=all": `[
		  {"iid":7,"state":"merged","source_branch":"GH-1","sha":"def","created_at":"2026-10-05T00:00:00Z"}]`,
	})

	got, err := Host{Name: "gh"}.PullsByHead(t.Context(), "GH-1")
	if err != nil || len(got) != 2 || got[0].Number != 5 || got[0].Status != Merged || got[0].HeadSHA != "abc" {
		t.Errorf("gh = %+v, %v", got, err)
	}

	got, err = Host{Name: "glab"}.PullsByHead(t.Context(), "GH-1")
	if err != nil || len(got) != 1 || got[0].HeadSHA != "def" || got[0].Status != Merged {
		t.Errorf("glab = %+v, %v", got, err)
	}
}
