package api

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/fixcommit"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

func write(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Every kind a task keeps is listed by kind and name, never by path, and
// only a listed name is served.
func TestArtifactsListAndPick(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root := storage.Root(dir)

	write(t, root.Plan("FT-9"), "# plan")
	write(t, filepath.Join(root.Spikes(), "FT-9.md"), "answer")
	write(t, filepath.Join(root.Handoffs(), "FT-9.md"), "handoff")
	write(
		t,
		filepath.Join(root.Verdicts("FT-9"), "1.md"),
		"task: FT-9\nsubject: plan FT-9\nverdict: proceed\n\n## Argument\n",
	)
	write(t, filepath.Join(root.Reviews("FT-9"), "2.md"), "findings")
	write(t, filepath.Join(root.Demo("FT-9"), "report.html"), "<img src=shots/a.png>")
	write(t, filepath.Join(root.Demo("FT-9"), "shots", "a.png"), "png")
	write(t, root.Plan("FT-10"), "another task")
	write(t, filepath.Join(dir, "secret.txt"), "outside every listing")

	files := taskfiles.All().List(root, "FT-9")

	var got []string
	for _, f := range files {
		got = append(got, f.Kind+":"+f.Name+":"+f.Title)
	}

	want := "plan:FT-9:Plan spike:FT-9:Spike report verdict:1:plan FT-9 findings:2:Review round 2 " +
		"handoff:FT-9:Handoff demo:report.html:Demo report demo:shots/a.png:shots/a.png"
	if strings.Join(got, " ") != want {
		t.Errorf("listed\n  %s\nwant\n  %s", strings.Join(got, " "), want)
	}

	if f, err := pick(files, taskfiles.Demo, "shots/a.png"); err != nil ||
		f.ContentType != "image/png" || !f.Supporting {
		t.Errorf("pick a demo image = %v, %v", f, err)
	}

	for _, name := range []string{"../secret.txt", "../../FT-10.md", "FT-10", "/etc/passwd"} {
		if _, err := pick(
			files,
			taskfiles.Demo,
			name,
		); connect.CodeOf(
			err,
		) != connect.CodeNotFound {
			t.Errorf("pick %q = %v, want NotFound", name, err)
		}
	}

	files[0].Size = MaxArtifact + 1
	if _, err := pick(
		files,
		taskfiles.Plan,
		"FT-9",
	); connect.CodeOf(
		err,
	) != connect.CodeResourceExhausted {
		t.Errorf("an oversized file = %v, want ResourceExhausted", err)
	}
}

// A task id that could leave the storage root is refused before any read.
func TestArtifactsRefuseAPathAsTask(t *testing.T) {
	t.Parallel()

	s := &artifactService{sup: &fakeSup{}}

	for _, task := range []string{"../plans", "", "a/b", ".hidden"} {
		if _, err := s.files(t.Context(), "/nowhere", task); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("task %q = %v, want InvalidArgument", task, err)
		}
	}
}

// findingsFile is a round's findings as review and resolve leave them.
const findingsFile = `task: FT-9
round: 1
reviewed: ea1850bf
pr: #34
reviewer: local
verdict: findings

## Findings

### 1.1 The flag is read twice
summary: the flag is parsed in two places
where: cmd/run.go:12
category: correctness and logic
severity: major
confidence: confirmed
verdict: fix
reason: one parse, passed down

### 1.2 A test name is vague
where: cmd/run_test.go:3
category: tests and docs
verdict: skip
reason: the name matches its neighbours
`

func names(files []*taskfiles.File) string {
	var got []string
	for _, f := range files {
		got = append(got, f.Kind+":"+f.Name)
	}

	return strings.Join(got, " ")
}

// A finished task's files are found where finish and a re-plan moved them,
// by their archive names, and no other task's files come with them.
func TestArtifactsListArchived(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root := storage.Root(dir)
	reviews := storage.ArchiveOf(root.Reviews(""))

	write(t, filepath.Join(root.Archive(), "FT-9.md"), "# the plan as shipped")
	write(t, filepath.Join(root.Archive(), "FT-9.1.md"), "# the plan a re-plan replaced")
	write(t, filepath.Join(reviews, "FT-9.1", "1.md"), findingsFile)
	write(t, filepath.Join(reviews, "FT-9.1", "closed"), "pr: 34\nhead: abc\nclosed: 2026-12-01T10:00:00Z\n")
	write(t, filepath.Join(reviews, "FT-9.2", "1.md"), findingsFile)
	write(t, filepath.Join(reviews, "FT-9.2", "2.md"), "not a findings file")
	write(t, filepath.Join(reviews, "FT-9.2", "closed"), "pr: 41\nhead: def\nclosed: 2026-12-05T10:00:00Z\n")
	write(t, filepath.Join(storage.ArchiveOf(root.Handoffs()), "FT-9.md"), "---\nhead: abc\n---\nrun the job")
	write(t, filepath.Join(root.Verdicts("FT-9"), "1.md"),
		"task: FT-9\nsubject: plan FT-9\nverdict: proceed with changes\nreason: one change\ndecision: folded\n")

	// another task's files, and names that only look like this task's
	write(t, filepath.Join(root.Archive(), "FT-90.md"), "another task")
	write(t, filepath.Join(root.Archive(), "FT-9.x.md"), "not an archive number")
	write(t, filepath.Join(reviews, "FT-90.1", "1.md"), findingsFile)

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root.Archive(), "FT-9.1.md"), old, old); err != nil {
		t.Fatal(err)
	}

	files := taskfiles.All().List(root, "FT-9")

	want := "plan:archive/FT-9 plan:archive/FT-9.1 verdict:1 " +
		"findings:FT-9.2/2 findings:FT-9.2/1 findings:FT-9.1/1 handoff:archive/FT-9"
	if got := names(files); got != want {
		t.Fatalf("listed\n  %s\nwant\n  %s", got, want)
	}

	for _, f := range files {
		if f.Kind != taskfiles.Verdict && !f.Archived {
			t.Errorf("%s is not marked archived", f.Name)
		}
	}

	if f, err := pick(files, taskfiles.Findings, "FT-9.2/1"); err != nil ||
		f.Series != "FT-9.2" {
		t.Errorf("pick an archived round = %v, %v", f, err)
	}

	// a plan archived by a finish and a plan written after it share the file
	// name FT-9.md: each opens as itself
	write(t, root.Plan("FT-9"), "# the plan of a follow-up")

	files = taskfiles.All().List(root, "FT-9")

	for name, want := range map[string]string{"FT-9": "# the plan of a follow-up", "archive/FT-9": "# the plan as shipped"} {
		f, err := pick(files, taskfiles.Plan, name)
		if err != nil {
			t.Fatalf("pick plan %q = %v", name, err)
		}

		if body, _ := os.ReadFile(f.Path); string(body) != want {
			t.Errorf("plan %q opens %q, want %q", name, body, want)
		}
	}

	for _, name := range []string{"FT-90.1/1", "FT-9.2/../../FT-90.1/1", "../FT-9.md", "FT-90", "archive/FT-90"} {
		for _, kind := range []string{taskfiles.Findings, taskfiles.Plan} {
			if _, err := pick(files, kind, name); connect.CodeOf(err) != connect.CodeNotFound {
				t.Errorf("pick %s %q = %v, want NotFound", kind, name, err)
			}
		}
	}
}

func noSources(t *testing.T) cardSources {
	t.Helper()

	return cardSources{
		kinds:   taskfiles.All(),
		project: "github.com/acme/widgets",
		saved:   func() (lookaround.Board, bool) { return lookaround.Board{}, false },
		refs:    func([]string) map[string]ledger.TaskRef { return nil },
		tracker: func(string) *f10v1.Task { return nil },
	}
}

// The card says the priority and the status as the saved board has them, and
// from the saved backlog for a task with no row there.
func TestTaskCardPriorityAndStatus(t *testing.T) {
	t.Parallel()

	here := true
	src := noSources(t)
	src.saved = func() (lookaround.Board, bool) {
		return lookaround.Board{Rows: []lookaround.Row{
			{Key: "FT-1", Task: &lookaround.Task{ID: "FT-1", Priority: "high", Status: "Doing"}, AgentHere: &here},
		}}, true
	}
	src.pool = func() (board.SavedPool, bool) {
		return board.SavedPool{Tasks: []lookaround.PoolTask{{ID: "FT-2", Priority: "low", Status: "Backlog"}}}, true
	}

	root := storage.Root(t.TempDir())

	for id, want := range map[string]string{"ft-1": "high Doing", "FT-2": "low Backlog", "FT-3": " "} {
		if c := taskCard(root, id, src); c.GetPriority()+" "+c.GetStatus() != want {
			t.Errorf("%s = %q %q, want %q", id, c.GetPriority(), c.GetStatus(), want)
		}
	}

	if on, off := taskCard(root, "FT-1", src), taskCard(root, "FT-2", src); !on.GetAgentHere() || off.AgentHere != nil {
		t.Errorf("agent here = %v, and with no row %v", on.AgentHere, off.AgentHere)
	}
}

// A finished task's card finds its plan, findings with how each was
// settled, handoff, verdict and request, with no board row to lean on.
func TestTaskCardOfAFinishedTask(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root := storage.Root(dir)
	reviews := storage.ArchiveOf(root.Reviews(""))

	write(t, filepath.Join(root.Archive(), "FT-9.md"), "# plan")
	write(t, filepath.Join(reviews, "FT-9.1", "1.md"), findingsFile)
	write(t, filepath.Join(reviews, "FT-9.1", "closed"), "pr: 34\nhead: abc\nclosed: 2026-12-01T10:00:00Z\n")
	write(t, filepath.Join(reviews, "FT-9.2", "1.md"), "not a findings file")
	write(t, filepath.Join(reviews, "FT-9.2", "closed"), "pr: 41\nhead: def\nclosed: 2026-12-05T10:00:00Z\n")
	write(t, filepath.Join(storage.ArchiveOf(root.Handoffs()), "FT-9.md"), "---\nhead: abc\n---\nrun the job")
	write(t, filepath.Join(root.Verdicts("FT-9"), "1.md"),
		"task: FT-9\nsubject: plan FT-9\nverdict: proceed with changes\nreason: one change\ndecision: folded\n")
	write(t, filepath.Join(root.Demo("FT-9"), storage.DemoURL), "https://example.com/demo/9\n")

	src := noSources(t)
	src.refs = func(ids []string) map[string]ledger.TaskRef {
		if strings.Join(ids, ",") != "FT-9" {
			t.Errorf("refs asked for %v, want the task alone", ids)
		}

		return map[string]ledger.TaskRef{
			"FT-9": {ID: "FT-9", Title: "Three quick repairs", URL: "https://example.com/9"},
		}
	}
	src.tracker = func(string) *f10v1.Task {
		t.Error("the tracker was asked, though the ledger knows the title")

		return nil
	}

	card := taskCard(root, "FT-9", src)

	if card.GetTask().GetTitle() != "Three quick repairs" || card.GetTask().GetUrl() != "https://example.com/9" {
		t.Errorf("task = %v", card.GetTask())
	}

	if card.GetPr().GetNumber() != 41 || card.GetPr().GetUrl() != "https://github.com/acme/widgets/pull/41" {
		t.Errorf("pr = %v, want the newest series' request", card.GetPr())
	}

	if len(card.GetEarlierPrs()) != 1 || card.GetEarlierPrs()[0].GetNumber() != 34 {
		t.Errorf("earlier prs = %v, want #34", card.GetEarlierPrs())
	}

	if !card.GetPlan().GetArchived() || !card.GetHandoff().GetArchived() {
		t.Errorf("plan = %v, handoff = %v, want both archived", card.GetPlan(), card.GetHandoff())
	}

	if d := card.GetDemo(); d.GetReport() != nil || d.GetUrl() != "https://example.com/demo/9" {
		t.Errorf("demo = %v, want the published url alone", d)
	}

	if v := card.GetVerdicts(); len(v) != 1 || v[0].GetVerdict() != "proceed with changes" ||
		v[0].GetJudged() != "plan" || v[0].GetDone() != "folded into plan" {
		t.Errorf("verdicts = %v", v)
	}

	rounds := card.GetRounds()
	if len(rounds) != 2 {
		t.Fatalf("rounds = %d, want 2", len(rounds))
	}

	// a file that does not parse is still listed, with nothing under it
	if rounds[0].GetFile().GetSeries() != "FT-9.2" || len(rounds[0].GetFindings()) != 0 {
		t.Errorf("the unparsable round = %v", rounds[0])
	}

	fs := rounds[1].GetFindings()
	if len(fs) != 2 || fs[0].GetVerdict() != "fix" || fs[0].GetReason() != "one parse, passed down" ||
		fs[0].GetSeverity() != "major" || fs[1].GetVerdict() != "skip" {
		t.Errorf("findings = %v", fs)
	}
}

// A task on the saved board takes its title, request, review state and
// what it waits on from the board, and asks the tracker nothing.
func TestTaskCardFromTheSavedBoard(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	write(t, root.Plan("FT-9"), "# plan")

	src := noSources(t)
	src.saved = func() (lookaround.Board, bool) {
		return lookaround.Board{Rows: []lookaround.Row{
			{
				Key: "FT-9", Stage: "in review",
				Task: &lookaround.Task{ID: "FT-9", Title: "Three quick repairs", After: "FT-8"},
				Where: lookaround.Where{
					PR: &lookaround.PRRef{Number: 34, Title: "Repair three things", State: "open", Checks: "green"},
				},
				Review:    &lookaround.ReviewFacts{Approvals: 1},
				BlockedBy: []string{"FT-8", "FT-7"},
				Next:      lookaround.Next{Text: "merge it"},
			},
			{Key: "FT-8", Task: &lookaround.Task{ID: "FT-8", Title: "Load the board at once"}},
		}, GeneratedAt: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}, true
	}
	src.refs = func(ids []string) map[string]ledger.TaskRef {
		if strings.Join(ids, ",") != "FT-7" {
			t.Errorf("refs asked for %v, want only the id the board has no title for", ids)
		}

		return map[string]ledger.TaskRef{"FT-7": {ID: "FT-7", Title: "An older task"}}
	}
	src.tracker = func(string) *f10v1.Task {
		t.Error("the tracker was asked for a task the saved board holds")

		return nil
	}

	card := taskCard(root, "FT-9", src)

	if card.GetTask().GetTitle() != "Three quick repairs" || card.GetStage() != "in review" {
		t.Errorf("task = %v, stage = %q", card.GetTask(), card.GetStage())
	}

	if pr := card.GetPr(); pr.GetTitle() != "Repair three things" || pr.GetChecks() != "green" {
		t.Errorf("pr = %v", pr)
	}

	if at := card.GetBoardAt(); at == nil || at.AsTime().Hour() != 12 {
		t.Errorf("board_at = %v, want the saved board's read time", at)
	}

	if card.GetReview().GetApprovals() != 1 || card.GetNext().GetText() != "merge it" {
		t.Errorf("review = %v, next = %v", card.GetReview(), card.GetNext())
	}

	if card.GetAfter().GetTitle() != "Load the board at once" {
		t.Errorf("after = %v", card.GetAfter())
	}

	if b := card.GetBlockedBy(); len(b) != 2 || b[0].GetTitle() != "Load the board at once" ||
		b[1].GetTitle() != "An older task" {
		t.Errorf("blocked by = %v", b)
	}

	if card.GetPlan().GetArchived() || card.GetDemo() != nil || card.GetHandoff() != nil ||
		len(card.GetVerdicts())+len(card.GetRounds()) != 0 {
		t.Errorf("card = %v, want the live plan and no other part", card)
	}
}

// A task nothing here knows asks the tracker once, and a task with no file
// at all has a card with no part.
func TestTaskCardOfAnUnknownTask(t *testing.T) {
	t.Parallel()

	asked := 0
	src := noSources(t)
	src.tracker = func(id string) *f10v1.Task {
		asked++

		return &f10v1.Task{Ref: &f10v1.TaskRef{Id: id, Title: "From the tracker"}, After: "FT-1"}
	}

	card := taskCard(storage.Root(t.TempDir()), "FT-9", src)

	if asked != 1 || card.GetTask().GetTitle() != "From the tracker" || card.GetAfter().GetId() != "FT-1" {
		t.Errorf("asked %d times, task = %v, after = %v", asked, card.GetTask(), card.GetAfter())
	}

	if card.GetPr() != nil || card.GetPlan() != nil || card.GetDemo() != nil || card.GetHandoff() != nil ||
		len(card.GetVerdicts())+len(card.GetRounds())+len(card.GetBlockedBy()) != 0 {
		t.Errorf("card = %v, want no part", card)
	}
}

func TestGetTaskCardRefusesAPathAsTask(t *testing.T) {
	t.Parallel()

	s := &artifactService{sup: &fakeSup{}}

	for _, task := range []string{"../plans", "", "a/b"} {
		req := connect.NewRequest(&f10v1.GetTaskCardRequest{Project: "/nowhere", Task: task})

		_, err := s.GetTaskCard(t.Context(), req)
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("task %q = %v, want InvalidArgument", task, err)
		}
	}
}

// A round's rules, its other sections and all a finding says reach the card,
// and a file older than those lines leaves them empty.
func TestFindingsRoundCarriesTheWholeFinding(t *testing.T) {
	t.Parallel()

	round := func(body string) *f10v1.FindingsRound {
		path := filepath.Join(t.TempDir(), "2.md")
		write(t, path, body)

		kind := taskfiles.All()[slices.IndexFunc(taskfiles.All(), func(k taskfiles.Kind) bool {
			return k.Word == taskfiles.Findings
		})]
		kind.Find = func(storage.Root, string) []*taskfiles.File {
			return []*taskfiles.File{{Name: "2", Path: path}}
		}

		got := findingsRound(taskfiles.Registry{kind}.List("root", "FT-9")[0])
		got.File = &f10v1.Artifact{Name: got.GetFile().GetName()}

		return got
	}

	got := round(`task: FT-9
round: 2
reviewer: local
verdict: findings

## Prior round

### 1.1 Read twice - fixed
One parse now.
where: cmd/run.go:12

## Task rules

- "one flag" - broken, 2.1
- a line in no shape

## Categories

- tests and docs: 1

## Findings

### 2.1 The flag is read twice
summary: two parses
where: cmd/run.go:12
severity: major
failure: the second wins
confidence: confirmed
The body. Fix: one parse.
verdict: fix
question: keep both?
answer: no
changed: one parse
commit: abc1234
`)

	want := &f10v1.FindingsRound{
		File: &f10v1.Artifact{Name: "2"}, Round: 2, Reviewer: "local", Verdict: "findings",
		Rules: []*f10v1.CardRule{
			{Text: "one flag", State: "broken", Note: "2.1"},
			{Text: "a line in no shape"},
		},
		Sections: []*f10v1.RoundSection{{Title: "Categories", Text: "- tests and docs: 1"}},
		Findings: []*f10v1.CardFinding{
			{
				Id:     "1.1",
				Title:  "Read twice",
				Where:  "cmd/run.go:12",
				Body:   "One parse now.",
				Prior:  true,
				Status: "fixed", Settled: "fix",
			},
			{
				Id:          "2.1",
				Title:       "The flag is read twice",
				Where:       "cmd/run.go:12",
				Severity:    "major",
				Verdict:     "fix",
				Summary:     "two parses",
				Failure:     "the second wins",
				Confidence:  "confirmed",
				Body:        "The body.",
				ProposedFix: "one parse.",
				Changed:     "one parse",
				Question:    "keep both?",
				Answer:      "no",
				Commit:      "abc1234",
				Settled:     "fix",
			},
		},
	}
	if !proto.Equal(got, want) {
		t.Errorf("round =\n%v\nwant\n%v", got, want)
	}

	old := round(findingsFile)
	if fd := old.GetFindings()[0]; old.GetRules() != nil || old.GetSections() != nil || fd.GetCommit() != "" ||
		fd.GetChanged() != "" || fd.GetReason() != "one parse, passed down" {
		t.Errorf("older round = %v", old)
	}
}

func TestFixOf(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	reviews := storage.ArchiveOf(root.Reviews(""))
	fixed := strings.Replace(findingsFile, "passed down\n", "passed down\ncommit: abc1234\n", 1)

	write(t, filepath.Join(root.Reviews("FT-9"), "1.md"), findingsFile)
	write(t, filepath.Join(reviews, "FT-9.1", "1.md"), fixed)
	write(t, filepath.Join(reviews, "FT-9.1", "closed"), "pr: 3\nhead: fff0000\noutcome: merged\n")
	write(t, filepath.Join(reviews, "FT-9.2", "1.md"), fixed)
	write(t, filepath.Join(reviews, "FT-9.2", "closed"), "pr: 4\nhead: eee0000\noutcome: closed\n")

	for round, want := range map[string][2]string{
		"1": {"", ""}, "FT-9.1/1": {"abc1234", "fff0000"}, "FT-9.2/1": {"abc1234", ""},
	} {
		got, err := fixOf(root, "FT-9", round, "1.1")
		if err != nil || got.Commit != want[0] || got.End != want[1] ||
			!slices.Equal(got.Paths, []string{"cmd/run.go"}) {
			t.Errorf("round %s = %+v, %v; want %v", round, got, err, want)
		}
	}

	for _, bad := range [][2]string{{"1", "1.2"}, {"1", "9.9"}, {"2", "1.1"}, {"../1", "1.1"}} {
		if _, err := fixOf(root, "FT-9", bad[0], bad[1]); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("round %s finding %s = %v, want NotFound", bad[0], bad[1], err)
		}
	}
}

func TestFixReplyLinksOnlyWhatTheHostHas(t *testing.T) {
	t.Parallel()

	found := fixcommit.Found{Place: fixcommit.Rewritten, Commit: "abc", Of: "def", Text: "+a"}
	if got := fixReply("github.com/o/r", "def", found); got.GetUrl() != "" ||
		got.GetRecorded() != "def" || got.GetDiff().GetCommit() != "def" {
		t.Errorf("unpushed = %v", got)
	}

	found.Pushed = true

	for project, want := range map[string]string{
		"github.com/o/r":  "https://github.com/o/r/commit/abc",
		"gitlab.com/o/r":  "https://gitlab.com/o/r/-/commit/abc",
		"git.example/o/r": "",
	} {
		if got := fixReply(project, "", found).GetUrl(); got != want {
			t.Errorf("%s = %q, want %q", project, got, want)
		}
	}

	if got := fixReply("", "", fixcommit.Found{}); got.GetPlace() != f10v1.FixPlace_FIX_PLACE_NOT_FOUND ||
		got.GetDiff() != nil {
		t.Errorf("nothing found = %v", got)
	}
}

// rows are a card's files as a list draws them.
func rows(card *f10v1.TaskCard) []string {
	var out []string

	for _, f := range card.GetFiles() {
		row := f.GetFile().GetKindName() + ": " + f.GetName()
		if f.GetNote() != "" {
			row += " (" + f.GetNote() + ")"
		}

		if f.GetEarlier() {
			row += " earlier"
		}

		if f.GetUrl() != "" {
			row += " " + f.GetUrl()
		}

		out = append(out, row)
	}

	return out
}

func expectRows(t *testing.T, card *f10v1.TaskCard, want ...string) {
	t.Helper()

	if got := rows(card); !slices.Equal(got, want) {
		t.Errorf("files =\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// The card lists every file with its name and note, the current one of each
// kind and the ones before it, and no screenshot of a demo.
func TestTaskCardListsItsFiles(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	verdict := "task: FT-9\nsubject: plan FT-9\nverdict: "

	write(t, root.DebugBrief("FT-9"), "task: FT-9\nreproduction: full\nconfidence: confirmed\n\n## Report\n")
	write(t, root.Plan("FT-9"), "# plan")
	write(t, filepath.Join(root.Archive(), "FT-9.md"), "# old plan")
	write(t, filepath.Join(root.Verdicts("FT-9"), "1.md"), verdict+"rethink\n")
	write(t, filepath.Join(root.Verdicts("FT-9"), "2.md"), verdict+"proceed with changes\n")
	write(t, filepath.Join(root.Reviews("FT-9"), "1.md"), findingsFile)
	write(t, filepath.Join(root.Reviews("FT-9"), "2.md"), "not a findings file")
	write(t, filepath.Join(root.Demo("FT-9"), storage.DemoHTML), "<p>")
	write(t, filepath.Join(root.Demo("FT-9"), "shots", "a.png"), "png")
	write(t, filepath.Join(root.Demo("FT-9"), storage.DemoURL), "https://example.com/demo")

	// the page comes first though the url was written after it
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root.Demo("FT-9"), storage.DemoHTML), old, old); err != nil {
		t.Fatal(err)
	}

	card := taskCard(root, "FT-9", noSources(t))
	expectRows(t, card,
		"brief: Debug brief (Cause confirmed)",
		"plan: Plan", "plan: Earlier plan earlier",
		"verdict: Verdict (Proceed with changes)", "verdict: Verdict (Rethink) earlier",
		"findings: Review round 2", "findings: Review round 1 (2 findings) earlier",
		"demo: Demo report", "demo: Published demo https://example.com/demo",
	)

	// the views of one kind keep their own order, from the first file
	if v := card.GetVerdicts(); len(v) != 2 || v[0].GetVerdict() != "rethink" {
		t.Errorf("verdicts = %v, want the first one first", v)
	}

	if r := card.GetRounds(); len(r) != 2 || r[0].GetRound() != 1 {
		t.Errorf("rounds = %v, want round 1 first", r)
	}

	// a url file with no address in it opens nothing, so no list shows it
	write(t, filepath.Join(root.Demo("FT-8"), storage.DemoURL), "not published")
	expectRows(t, taskCard(root, "FT-8", noSources(t)))
}

// A finished bug's brief is on its card from the archive.
func TestTaskCardFindsAnArchivedBrief(t *testing.T) {
	t.Parallel()

	root := storage.Root(t.TempDir())
	write(t, filepath.Join(storage.ArchiveOf(root.Debug()), "FT-9.md"), "reproduction: not a bug\n")

	card := taskCard(root, "FT-9", noSources(t))
	expectRows(t, card, "brief: Debug brief (Not a bug)")

	if f := card.GetFiles()[0].GetFile(); !f.GetArchived() || f.GetName() != "archive/FT-9" {
		t.Errorf("brief = %v, want the archived one", f)
	}
}

// A kind added to the registry alone is listed, opens, and is on the card.
func TestANewKindNeedsOnlyTheRegistry(t *testing.T) {
	f := followedAt(t)
	root := f.target.Layout.StorageRoot
	kinds := append(taskfiles.All(), taskfiles.Kind{
		Word: "sketch", Dir: "sketches", Name: "Sketch",
		Find: func(root storage.Root, task string) []*taskfiles.File {
			return []*taskfiles.File{{Name: task, Path: filepath.Join(root.Path(), "sketches", task+".md")}}
		},
		Read: func(string, string) taskfiles.Facts { return taskfiles.Facts{Note: "Rough"} },
	})
	s := &artifactService{sup: f.sup, kinds: kinds}

	write(t, filepath.Join(root.Path(), "sketches", "FT-1.md"), "a sketch")
	write(t, filepath.Join(root.Demo("FT-1"), storage.DemoHTML), "<img src=a.png>")
	write(t, filepath.Join(root.Demo("FT-1"), "a.png"), "png")

	list, err := s.ListArtifacts(
		t.Context(),
		connect.NewRequest(&f10v1.ListArtifactsRequest{Project: f.dir, Task: "FT-1"}),
	)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, a := range list.Msg.GetArtifacts() {
		got = append(got, a.GetKindName()+":"+a.GetName())
	}

	if want := "demo:report.html sketch:FT-1"; strings.Join(got, " ") != want {
		t.Errorf("listed %v, want %s", got, want)
	}

	expectRows(t, taskCard(root, "FT-1", cardSources{kinds: kinds, saved: noSources(t).saved, refs: noSources(t).refs}),
		"demo: Demo report", "sketch: Sketch (Rough)")

	for _, c := range []struct {
		req  *f10v1.GetArtifactRequest
		want string
	}{
		{&f10v1.GetArtifactRequest{KindName: "sketch", Name: "FT-1"}, "a sketch"},
		// what a report shows is read, though no list has it
		{&f10v1.GetArtifactRequest{KindName: "demo", Name: "a.png"}, "png"},
		// a client older than the word
		{&f10v1.GetArtifactRequest{Kind: f10v1.ArtifactKind_ARTIFACT_KIND_DEMO, Name: "a.png"}, "png"},
	} {
		c.req.Project, c.req.Task = f.dir, "FT-1"

		res, err := s.GetArtifact(t.Context(), connect.NewRequest(c.req))
		if err != nil || string(res.Msg.GetContent()) != c.want {
			t.Errorf("get %v = %q, %v, want %q", c.req, res.Msg.GetContent(), err, c.want)
		}
	}
}
