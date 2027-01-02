package api

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/board"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
	"github.com/amberpixels/f10/cli/internal/tasksize"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
)

func (s *artifactService) GetTaskCard(
	ctx context.Context,
	req *connect.Request[f10v1.GetTaskCardRequest],
) (*connect.Response[f10v1.GetTaskCardResponse], error) {
	task := req.Msg.GetTask()
	if !artifactTask.MatchString(task) {
		return nil, invalid("task " + strconv.Quote(task) + " is not a task id")
	}

	t, err := projectTarget(ctx, s.sup, req.Msg.GetProject(), "artifacts")
	if err != nil {
		return nil, err
	}

	main := cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot)
	project := ledger.Where(ctx, main).Project

	src := cardSources{
		project: project,
		kinds:   s.kinds,
		saved:   func() (lookaround.Board, bool) { return savedBoard(ctx, t) },
		refs:    func(ids []string) map[string]ledger.TaskRef { return ledger.LookupRefs(ctx, project, ids) },
		size:    func(id string) string { return tasksize.Read(ctx, project, id)[tasksize.Key(id)].Size },
		pool: func() (board.SavedPool, bool) {
			cfg, _, err := scope.ReadBoardConfig()
			if err != nil {
				return board.SavedPool{}, false
			}

			return board.SavedPoolOf(ctx, project, main, board.People(cfg.People))
		},
		tracker: func(id string) *f10v1.Task {
			r, err := t.Reference(ctx, id)
			if err != nil {
				return nil
			}

			doc, err := taskwrite.Read(ctx, t, r)
			if err != nil {
				return nil
			}

			return taskOf(t, r, doc)
		},
		ed:          edition.From(ctx),
		clickMerges: t.Effective.ClickMerges(),
		services: func(id string) ([]*f10v1.ServiceRun, []*f10v1.OutsideServer) {
			svc, err := servicesOf(ctx, t)
			// a project with no service pays for one folder read and no more,
			// since a task's page is read again on every live event
			if err != nil || svc.quiet(ctx) {
				return nil, nil
			}

			list, err := svc.list(ctx, id)
			if err != nil {
				return nil, nil
			}

			runs := list.GetRuns()
			// a task with no worktree has nowhere to start one: only what ran is shown
			if _, ok := svc.checkoutOfTask(id); !ok {
				runs = slices.DeleteFunc(runs, func(r *f10v1.ServiceRun) bool { return r.GetRun() == "" })
			}

			// a shared service is on the card once it is up: the task's work leans on it
			for _, r := range list.GetShared() {
				if r.GetRun() != "" {
					runs = append(runs, r)
				}
			}

			return runs, list.GetOutside()
		},
		explains: func(id string) []*f10v1.Record {
			// a folder that cannot be read leaves the section out, not the card
			recs, _ := records.List(t.Layout.StorageRoot, records.Filter{Kind: records.Explain, Task: id, Latest: true})

			return recordsOf(ctx, main, recs)
		},
		questions: func(id string) []asks.Ask {
			return asks.TaskHistory(asks.Dir(ctx), t.Layout.StorageRoot.Path(), id)
		},
		stopped: func(id string) bool {
			return slices.ContainsFunc(drivestore.Stopped(t.Layout.StorageRoot.Path()), func(l drivestore.Live) bool {
				return l.Holds(id)
			})
		},
	}

	return connect.NewResponse(&f10v1.GetTaskCardResponse{Card: taskCard(t.Layout.StorageRoot, task, src)}), nil
}

// cardSources is where a card's facts come from besides the storage root.
// They are asked in the fields' order, and only the tracker leaves the
// machine.
type cardSources struct {
	project string // the project id, which a request's address is built on
	kinds   taskfiles.Registry
	saved   func() (lookaround.Board, bool)
	refs    func(ids []string) map[string]ledger.TaskRef
	tracker func(id string) *f10v1.Task // nil for a task the tracker does not give
	ed      edition.Edition             // names the commands a row's next move is matched against
	// clickMerges is the project letting a person's Finish in f10 web merge
	clickMerges bool
	// stopped reports a stopped batch that holds the task, nil for none
	stopped func(id string) bool
	// services is the task's declared services as they stand and the
	// servers started outside in its worktree, nil for none read
	services func(id string) ([]*f10v1.ServiceRun, []*f10v1.OutsideServer)
	// explains is the saved explains about the task, nil for none read
	explains func(id string) []*f10v1.Record
	// size is the size recorded here, for a task the saved board does not
	// hold. Nil knows none
	size func(id string) string
	// pool is the saved backlog, for a task the saved board has no row of.
	// Nil knows none
	pool func() (board.SavedPool, bool)
	// questions is the task's answered asks, nil for none read
	questions func(id string) []asks.Ask
}

// taskCard is everything root and src hold about task. A part that does
// not exist stays nil, so the client draws no section for it.
func taskCard(root storage.Root, task string, src cardSources) *f10v1.TaskCard {
	card := &f10v1.TaskCard{Task: &f10v1.TaskRef{Id: task}}
	if src.size != nil {
		card.Size = src.size(task)
	}

	saved, _ := src.saved()
	titles := map[string]*f10v1.TaskRef{}
	after := ""

	var (
		blocked []string
		row     *lookaround.Row
	)

	for _, r := range saved.Rows {
		if r.Task != nil {
			titles[strings.ToLower(r.Task.ID)] = boardTaskOf(r.Task).GetRef()
		}

		// a follow-up on a finished task has a row and no tracker task
		if !strings.EqualFold(r.Key, task) {
			continue
		}

		card.Stage, blocked, row = r.Stage, r.BlockedBy, &r
		card.Size = cmp.Or(r.Size, card.GetSize())
		card.AgentHere = r.AgentHere
		if r.Task != nil {
			after = r.Task.After
			card.Priority, card.Status = r.Task.Priority, r.Task.Status
		}

		if !saved.GeneratedAt.IsZero() {
			card.BoardAt = timestamppb.New(saved.GeneratedAt)
		}

		card.Pr = prRefOf(r.Where.PR)
		card.Review = reviewOf(r.Review)
		card.PartOpen = r.Where.PR != nil && r.Where.PR.State == forge.Open

		card.Progress = progressOf(r, src.project)

		if r.Next.Command != "" || r.Next.Text != "" {
			card.Next = &f10v1.Next{Command: r.Next.Command, Text: r.Next.Text}
		}

		// nothing is asked of a person while f10 works on the task
		if r.Progress == nil || r.Progress.Mover != lookaround.MoverDrive {
			card.Actions = cardActions(r, src)
		}
	}

	if (row == nil || row.Task == nil) && src.pool != nil {
		card.Priority, card.Status = pooled(src.pool, task)
	}

	// the ids whose title the board did not give, asked of the ledger at once
	want := []string{task}
	if after != "" {
		want = append(want, after)
	}

	want = append(want, blocked...)

	// a lead's members and a member's lead, named by their titles too
	if row != nil {
		if row.In != "" {
			want = append(want, row.In)
		}

		if row.Bundle != nil {
			for _, m := range row.Bundle.Members {
				want = append(want, m.Key)
			}
		}
	}

	var missing []string

	for _, id := range want {
		if titles[strings.ToLower(id)].GetTitle() == "" {
			missing = append(missing, id)
		}
	}

	if len(missing) > 0 {
		for id, r := range src.refs(missing) {
			titles[strings.ToLower(id)] = &f10v1.TaskRef{Id: r.ID, Title: r.Title, Url: r.URL, ApiUrl: r.APIURL}
		}
	}

	ref := func(id string) *f10v1.TaskRef {
		if r := titles[strings.ToLower(id)]; r != nil {
			return r
		}

		return &f10v1.TaskRef{Id: id}
	}

	card.Task = ref(task)

	// the tracker only when nothing here knows the title
	if card.GetTask().GetTitle() == "" && src.tracker != nil {
		if tr := src.tracker(task); tr != nil {
			card.Task = tr.GetRef()

			if after == "" {
				after = tr.GetAfter()
			}
		}
	}

	if after != "" {
		card.After = ref(after)
	}

	for _, id := range blocked {
		card.BlockedBy = append(card.BlockedBy, ref(id))
	}

	if row != nil {
		card.Bundle = bundleOf(*row, src.project, func(m lookaround.Member) *f10v1.TaskRef { return ref(m.Key) })

		card.SignOff = signOffOf(row.SignOff)

		if row.In != "" {
			card.InBundle = ref(row.In)
		}
	}

	cardRequests(card, root, task, saved, src.project)
	cardFiles(card, root, task, src.kinds.List(root, task))

	if src.services != nil {
		card.Services, card.Outside = src.services(task)
	}

	if src.explains != nil {
		card.Explains = src.explains(task)
	}

	if src.questions != nil {
		for _, a := range src.questions(task) {
			card.Questions = append(card.Questions, asks.Message(a))
		}
	}

	return card
}

// pooled is the priority and the status the saved backlog has of a task.
func pooled(pool func() (board.SavedPool, bool), task string) (string, string) {
	saved, ok := pool()
	if !ok {
		return "", ""
	}

	for _, t := range saved.Tasks {
		if strings.EqualFold(t.ID, task) {
			return t.Priority, t.Status
		}
	}

	return "", ""
}

// cardActions is what the row's stage offers, read from its next move so the
// card, the board and a command's next line share the one table. An ask and
// a stopped batch come first, because they are what the task waits on.
func cardActions(r lookaround.Row, src cardSources) []*f10v1.CardAction {
	if !taskKey(r.Key) {
		return nil
	}

	var out []*f10v1.CardAction

	add := func(kind f10v1.CardActionKind, command string) {
		out = append(out, &f10v1.CardAction{Kind: kind, Command: command})
	}

	// findings a review left to a person wait on the request, not in the inbox
	if r.Stage == lookaround.StageAsksWaiting && r.StageFrom == lookaround.FromLocal {
		add(f10v1.CardActionKind_CARD_ACTION_KIND_ANSWER, "")
	}

	if src.stopped != nil && src.stopped(r.Key) {
		add(f10v1.CardActionKind_CARD_ACTION_KIND_RESUME, "")
	}

	switch r.Next.Command {
	case "":
	case nextaction.Finish.For(src.ed, r.Key):
		// a merged request is only cleaned up, which merges nothing
		if r.Stage == lookaround.StageMergedUnfinished || src.clickMerges {
			add(f10v1.CardActionKind_CARD_ACTION_KIND_FINISH, "")
		} else if r.Where.PR != nil {
			add(f10v1.CardActionKind_CARD_ACTION_KIND_OPEN_PR, "")
		}
	case nextaction.Start.For(src.ed, r.Key):
		add(f10v1.CardActionKind_CARD_ACTION_KIND_START, "")
	case nextaction.Resolve.For(src.ed, r.Key):
		add(f10v1.CardActionKind_CARD_ACTION_KIND_SETTLE, r.Next.Command)
	}

	// the board has no next command for a review once commits came after one
	if c := reviewCommand(src.ed, r); c != "" {
		add(f10v1.CardActionKind_CARD_ACTION_KIND_REVIEW, c)
	}

	return out
}

// reviewCommand has the task's agent review the open request, "" where that
// is not the move.
func reviewCommand(ed edition.Edition, r lookaround.Row) string {
	pr, p := r.Where.PR, r.Progress
	if !taskKey(r.Key) || pr == nil || pr.State != forge.Open || pr.Draft || p == nil || p.About == nil {
		return ""
	}

	switch p.About.Kind {
	case lookaround.KindReview, lookaround.KindReviewAgain:
		return nextaction.Review.For(ed, r.Key)
	}

	return ""
}

// cardRequests adds the requests of the task's finished review series. The
// newest stands as the task's request when the board holds none for it,
// which is a finished task's case.
func cardRequests(card *f10v1.TaskCard, root storage.Root, task string, saved lookaround.Board, project string) {
	known := map[int]*f10v1.PrRef{}

	for _, r := range saved.Rows {
		if pr := r.Where.PR; pr != nil {
			known[pr.Number] = prRefOf(pr)
		}
	}

	var earlier []*f10v1.PrRef

	for _, dir := range archive.ClosedPRs(root.Reviews(task)) {
		n := archive.ReadSeriesEnd(dir).PR
		if n <= 0 || n == int(card.GetPr().GetNumber()) {
			continue
		}

		pr := known[n]
		if pr == nil {
			pr = &f10v1.PrRef{Number: int32(n), Url: requestURL(project, n)} //nolint:gosec // a request number
		}

		earlier = append(earlier, pr)
	}

	if card.GetPr() == nil && len(earlier) > 0 {
		card.Pr, earlier = earlier[len(earlier)-1], earlier[:len(earlier)-1]
	}

	card.EarlierPrs = earlier
}

// requestURL is where request n of project opens, built from the project
// id for the two hosts f10 knows. Any other host gets "", so no dead link
// shows.
func requestURL(project string, n int) string {
	return hostURL(project, "/pull/", "/-/merge_requests/", strconv.Itoa(n))
}

// commitURL is where a commit of project opens, under requestURL's rule.
func commitURL(project, sha string) string { return hostURL(project, "/commit/", "/-/commit/", sha) }

func hostURL(project, github, gitlab, name string) string {
	switch {
	case strings.HasPrefix(project, "github.com/"):
		return "https://" + project + github + name
	case strings.HasPrefix(project, "gitlab.com/"):
		return "https://" + project + gitlab + name
	}

	return ""
}

// cardFiles gives the card the task's files as the registry lists them, and
// the parts that show one kind in a view of its own.
func cardFiles(card *f10v1.TaskCard, root storage.Root, task string, files []*taskfiles.File) {
	var (
		demo   f10v1.Demo
		rounds []*taskfiles.File
	)

	for _, f := range taskfiles.Shown(files) {
		a := artifactOf(f)

		card.Files = append(card.Files, &f10v1.CardFile{
			File: a, Name: f.Label, Note: f.Facts().Note, Earlier: f.Earlier, Url: f.URL,
		})

		switch f.Kind {
		case taskfiles.Plan:
			if f.Earlier {
				//nolint:staticcheck // kept for clients older than files
				card.EarlierPlans = append(card.EarlierPlans, a)
			} else {
				card.Plan = a
			}
		case taskfiles.Spike:
			if !f.Earlier {
				card.Spike = a //nolint:staticcheck // kept for clients older than files
			}
		case taskfiles.Handoff:
			if !f.Earlier {
				card.Handoff = a
			}
		case taskfiles.Verdict:
			v := &f10v1.CardVerdict{File: a}

			if parsed := f.Facts().Verdict; parsed != nil {
				v.Judged, v.Verdict, v.Reason = parsed.Judged, parsed.Outcome.Verdict, parsed.Outcome.Reason
				v.Done = parsed.Outcome.Done()
			}

			card.Verdicts = append(card.Verdicts, v)
		case taskfiles.Findings:
			rounds = append(rounds, f)
		case taskfiles.Demo:
			if f.Name == storage.DemoHTML {
				demo.Report = a
			}
		}
	}

	// the views of these two read a series from its first file
	slices.Reverse(card.GetVerdicts())

	for len(rounds) > 0 {
		n := slices.IndexFunc(rounds, func(f *taskfiles.File) bool { return f.Series != rounds[0].Series })
		if n < 0 {
			n = len(rounds)
		}

		for _, f := range slices.Backward(rounds[:n]) {
			card.Rounds = append(card.Rounds, findingsRound(f))
		}

		rounds = rounds[n:]
	}

	demo.Url = root.DemoPublished(task)

	if demo.GetReport() != nil || demo.GetUrl() != "" {
		card.Demo = &demo
	}
}

// findingsRound is one findings file with its findings. A file that does
// not parse is the file alone, so one bad file never empties the card.
func findingsRound(f *taskfiles.File) *f10v1.FindingsRound {
	out := &f10v1.FindingsRound{File: artifactOf(f)}

	n, _ := strconv.Atoi(path.Base(f.Name))
	out.Round = int32(n) //nolint:gosec // a round number

	parsed := f.Facts().Findings
	if parsed == nil {
		return out
	}

	out.Reviewer, out.Verdict = parsed.Reviewer, parsed.Verdict

	for _, fd := range parsed.Findings {
		out.Findings = append(out.Findings, &f10v1.CardFinding{
			Id: fd.ID, Title: fd.Title, Severity: fd.Severity, Category: fd.Category,
			Verdict: fd.Verdict, Reason: fd.Reason, Where: fd.Where,
			Summary: fd.Summary, Failure: fd.Failure, Confidence: fd.Confidence, Body: fd.Body, ProposedFix: fd.Fix,
			Changed: fd.Changed, Question: fd.Question, Answer: fd.Answer, Commit: fd.Commit,
			Source: fd.Source, Prior: fd.Prior, Status: fd.Status, Settled: fd.Settled(),
		})
	}

	for _, r := range parsed.Rules {
		out.Rules = append(out.Rules, &f10v1.CardRule{Text: r.Text, State: r.State, Note: r.Note})
	}

	for _, line := range parsed.BadRules {
		out.Rules = append(out.Rules, &f10v1.CardRule{Text: strings.TrimPrefix(line, "- ")})
	}

	for _, sec := range parsed.Sections {
		if sec.Text != "" {
			out.Sections = append(out.Sections, &f10v1.RoundSection{Title: sec.Title, Text: sec.Text})
		}
	}

	return out
}

// savedBoard is t's board as last saved, false with none.
func savedBoard(ctx context.Context, t *target.Target) (lookaround.Board, bool) {
	cfg, _, err := scope.ReadBoardConfig()
	if err != nil {
		return lookaround.Board{}, false
	}

	return board.Saved(ctx, t, time.Now(), board.People(cfg.People))
}

func prRefOf(pr *lookaround.PRRef) *f10v1.PrRef {
	if pr == nil {
		return nil
	}

	return &f10v1.PrRef{
		Number: int32(pr.Number), //nolint:gosec // a request number
		Title:  pr.Title, Url: pr.URL, State: pr.State, Draft: pr.Draft,
		Head: pr.Head, Base: pr.Base, Mergeable: pr.Mergeable, Checks: pr.Checks, Text: pr.Text,
		HeldBy: pr.HeldBy, LandedOn: pr.LandedOn,
	}
}

func reviewOf(r *lookaround.ReviewFacts) *f10v1.ReviewFacts {
	if r == nil {
		return nil
	}

	return &f10v1.ReviewFacts{
		Step: r.Step, Round: int32(r.Round), Open: int32(r.Open), Asks: int32(r.Asks), //nolint:gosec // small counts
		Approvals: int32(r.Approvals), ChangesRequested: int32(r.ChangesRequested), //nolint:gosec // small counts
		RemoteOpen: r.RemoteOpen,
	}
}
