package api

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/auditreport"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A record saved while the server runs is listed and opened, on the task's
// card too, with no restart and whatever became of its branch.
func TestRecordServiceOverTheWire(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "widgets")
	repo := gitxtest.Init(t, dir, "main")
	write(t, filepath.Join(dir, ".f10", "instructions", "project.md"),
		"---\ntracker:\n  kind: github\n  id: FT-###\n---\n# demo\n")
	repo.Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	srv := httptest.NewServer(Handler(&fakeSup{}))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewRecordServiceClient(srv.Client(), srv.URL)

	list := func(req *f10v1.ListRecordsRequest) *f10v1.ListRecordsResponse {
		t.Helper()

		req.Project = dir

		res, err := c.ListRecords(t.Context(), connect.NewRequest(req))
		if err != nil {
			t.Fatal(err)
		}

		return res.Msg
	}

	if got := list(&f10v1.ListRecordsRequest{}); got.GetTotal() != 0 {
		t.Fatalf("an empty project lists %v", got)
	}

	root := storage.InRepo(dir)
	for i := range 2 {
		if _, err := explain.Save(root.Explains(), explain.Draft{
			Meta: explain.Meta{
				Subject: "Grace period", Task: "FT-9", Branch: "gone", Mode: explain.ModePaced, Read: 1, Total: 2,
				Commit:  strings.TrimSpace(repo.Git("rev-parse", "HEAD")),
				Written: time.Date(2026, 12, 30, 1, 2, i, 0, time.UTC),
			},
			Header: "the intro",
			Beats:  []explain.Beat{{Text: "one", QAs: []explain.QA{{Question: "why?", Answer: "so"}}}, {Text: "two"}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	write(t, filepath.Join(root.Explains(), "old.md"), "# Old\n\nkept as it was\n")
	write(t, filepath.Join(dir, ".f10", "audits", "2026-11-11-1242-7b91a65.md"), "window: all\n\n## Verdict\n")

	got := list(&f10v1.ListRecordsRequest{Task: "FT-9", Limit: 1})
	if len(got.GetRecords()) != 1 || got.GetTotal() != 2 {
		t.Fatalf("listed %v", got)
	}

	r := got.GetRecords()[0]
	if r.GetName() != "FT-9.20261230-010201" || !r.GetPaced() || r.GetRead() != 1 || r.GetBeats() != 2 ||
		r.GetMoved().GetState() != f10v1.MovedState_MOVED_STATE_BRANCH_GONE {
		t.Errorf("record %v", r)
	}

	if rows := list(&f10v1.ListRecordsRequest{Task: "FT-9", Latest: true}); rows.GetTotal() != 1 ||
		rows.GetRecords()[0].GetName() != r.GetName() {
		t.Errorf("newest versions = %v", rows)
	}

	if all := list(&f10v1.ListRecordsRequest{}); all.GetTotal() != 4 {
		t.Errorf("both kinds = %d records, want 4", all.GetTotal())
	}

	open := func(kind f10v1.RecordKind, name string) (*f10v1.GetRecordResponse, error) {
		res, err := c.GetRecord(
			t.Context(),
			connect.NewRequest(&f10v1.GetRecordRequest{Project: dir, Kind: kind, Name: name}),
		)
		if err != nil {
			return nil, err
		}

		return res.Msg, nil
	}

	const kind = f10v1.RecordKind_RECORD_KIND_EXPLAIN

	full, err := open(kind, r.GetName())
	if err != nil || len(full.GetBeats()) != 2 || full.GetBeats()[0].GetQuestions()[0].GetAnswer() != "so" ||
		full.GetIntro() != "the intro" || strings.Contains(full.GetText(), "subject:") {
		t.Errorf("opened %v, %v", full, err)
	}

	if v := full.GetVersions(); len(v) != 2 || v[0].GetName() != r.GetName() || v[1].GetRead() != 1 ||
		v[1].GetMoved() != nil {
		t.Errorf("versions %v", v)
	}

	if old, err := open(kind, "old"); err != nil || len(old.GetBeats()) != 0 ||
		old.GetText() != "# Old\n\nkept as it was\n" {
		t.Errorf("an old record = %v, %v", old, err)
	}

	write(
		t,
		filepath.Join(dir, ".f10", "audits", "2026-11-12-1242-7b91a65.md"),
		"window: v1\n\n## Bugs\n\n**B1. one** - verified (a-1)\n\n## Phases\n\n**Theme A** (minor)\n- **a-1** (B1). severity: low.\n  target: x\n\n## Tasks\n\n- FT-3: B1\n",
	)

	const audit = f10v1.RecordKind_RECORD_KIND_AUDIT

	for _, a := range list(&f10v1.ListRecordsRequest{Kind: audit}).GetRecords() {
		if known := a.Bugs != nil && a.GetBugs() == 1 && a.GetFindings() == 1; known != (a.GetSubject() == "v1") {
			t.Errorf("audit %s counts %v and %v", a.GetSubject(), a.Bugs, a.Findings)
		}
	}

	report, err := open(audit, "2026-11-12-1242-7b91a65")
	if err != nil || len(report.GetSections()) != 4 {
		t.Fatalf("audit = %v, %v", report, err)
	}

	bug := report.GetSections()[1].GetBlocks()[1].GetFinding()
	if bug.GetTitle() != "one" || bug.GetSameAs() != 0 || strings.Join(bug.GetTasks(), "") != "FT-3" {
		t.Errorf("the bug = %v", bug)
	}

	if again := report.GetSections()[2].GetBlocks()[1].GetFinding(); again.GetSameAs() != 1 {
		t.Errorf("the cluster's = %v, want it to be the first bug", again)
	}

	for _, name := range []string{"../instructions/project", "/etc/passwd", "nope"} {
		if _, err := open(kind, name); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%q = %v, want NotFound", name, err)
		}
	}

	if _, err := open(
		f10v1.RecordKind_RECORD_KIND_UNSPECIFIED,
		"old",
	); connect.CodeOf(
		err,
	) != connect.CodeInvalidArgument {
		t.Errorf("no kind = %v, want InvalidArgument", err)
	}

	card, err := f10v1connect.NewArtifactServiceClient(srv.Client(), srv.URL).
		GetTaskCard(t.Context(), connect.NewRequest(&f10v1.GetTaskCardRequest{Project: dir, Task: "FT-9"}))
	if err != nil || len(card.Msg.GetCard().GetExplains()) != 1 {
		t.Errorf("card = %v, %v, want its explain once, at its newest version", card, err)
	}
}

func TestAnAuditsSectionsSayTheirPart(t *testing.T) {
	t.Parallel()

	got := sectionsOf(auditreport.Parse("## Verdict\nIt holds.\n## Bugs\n## Method\n"))
	if len(got) != 3 || got[0].GetPart() != "verdict" || got[1].GetPart() != "findings" || got[2].GetPart() != "" {
		t.Errorf("sections = %v", got)
	}
}
