package api

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/auditreport"
	"github.com/amberpixels/f10/cli/internal/explain"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/target"
)

// defaultRecords is a listing's length when the request names none, since
// each record returned may cost a few git calls.
const defaultRecords = 50

type recordService struct{ sup Supervisor }

// kindOf is the records kind a request names, "" for none.
func kindOf(k f10v1.RecordKind) (records.Kind, error) {
	switch k {
	case f10v1.RecordKind_RECORD_KIND_UNSPECIFIED:
		return "", nil
	case f10v1.RecordKind_RECORD_KIND_EXPLAIN:
		return records.Explain, nil
	case f10v1.RecordKind_RECORD_KIND_AUDIT:
		return records.Audit, nil
	}

	return "", invalid("the request names an unknown kind of record")
}

func (s *recordService) ListRecords(
	ctx context.Context,
	req *connect.Request[f10v1.ListRecordsRequest],
) (*connect.Response[f10v1.ListRecordsResponse], error) {
	m := req.Msg
	ctx, caller := withCaller(ctx, req, m.GetCaller())

	kind, err := kindOf(m.GetKind())
	if err != nil {
		return nil, err
	}

	if m.GetLimit() < 0 {
		return nil, invalid("limit is a number of records, 0 for the default")
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), caller, "records")
	if err != nil {
		return nil, err
	}

	task := strings.TrimSpace(m.GetTask())
	if task != "" {
		task = t.IDOf(ctx)(task)
	}

	recs, err := records.List(
		t.Layout.StorageRoot,
		records.Filter{Kind: kind, Task: task, Subject: m.GetSubject(), Latest: m.GetLatest()},
	)
	if err != nil {
		return nil, err
	}

	total := len(recs)
	recs = recs[:min(total, cmp.Or(int(m.GetLimit()), defaultRecords))]

	return connect.NewResponse(&f10v1.ListRecordsResponse{
		Records: recordsOf(ctx, repoOf(t), recs),
		Total:   int32(total), //nolint:gosec // a count of files
	}), nil
}

func (s *recordService) GetRecord(
	ctx context.Context,
	req *connect.Request[f10v1.GetRecordRequest],
) (*connect.Response[f10v1.GetRecordResponse], error) {
	m := req.Msg
	ctx, caller := withCaller(ctx, req, m.GetCaller())

	kind, err := kindOf(m.GetKind())
	if err != nil {
		return nil, err
	}

	if kind == "" {
		return nil, invalid("name the record's kind: the same name may be in both")
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), caller, "records")
	if err != nil {
		return nil, err
	}

	rec, text, err := records.Open(t.Layout.StorageRoot, kind, m.GetName())

	switch {
	case errors.Is(err, records.ErrNotFound):
		return nil, connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, records.ErrTooLarge):
		return nil, connect.NewError(connect.CodeResourceExhausted, err)
	case err != nil:
		return nil, err
	}

	out := &f10v1.GetRecordResponse{
		Record: recordsOf(ctx, repoOf(t), []records.Record{rec})[0], Text: text,
	}

	// only a record with the header has beats f10 wrote: an old one is its text
	if _, _, ok := explain.ParseMeta(text); ok && kind == records.Explain {
		d := explain.Parse(text)
		out.Text, out.Intro, out.Settled = d.Text(), d.Header, d.Settled

		for _, b := range d.Beats {
			beat := &f10v1.Beat{Text: b.Text}
			for _, qa := range b.QAs {
				beat.Questions = append(beat.Questions, &f10v1.BeatQuestion{Question: qa.Question, Answer: qa.Answer})
			}

			out.Beats = append(out.Beats, beat)
		}
	}

	if kind == records.Explain {
		// without its versions the record itself still opens
		versions, _ := records.Versions(t.Layout.StorageRoot, rec)
		for _, v := range versions {
			out.Versions = append(out.Versions, recordOf(v))
		}
	}

	if kind == records.Audit {
		out.Sections = sectionsOf(auditreport.Parse(text))
	}

	return connect.NewResponse(out), nil
}

func sectionsOf(r *auditreport.Report) []*f10v1.AuditSection {
	// All lists the bugs first, so a bug's place in it is its place among them
	all := r.All()
	out := make([]*f10v1.AuditSection, len(r.Sections))

	for i, s := range r.Sections {
		out[i] = &f10v1.AuditSection{Title: s.Title}

		for _, b := range s.Blocks {
			block := &f10v1.AuditBlock{Text: b.Text}

			if f := b.Finding; f != nil {
				block.Finding = &f10v1.AuditFinding{
					Number: f.Number, Ids: f.IDs, Title: f.Title, State: f.State,
					Severity: f.Severity, Where: f.Where, Tasks: f.Tasks,
				}

				if f.Same != nil {
					block.Finding.SameAs = int32(slices.Index(all, f.Same) + 1) //nolint:gosec // a count of findings
				}
			}

			out[i].Blocks = append(out[i].Blocks, block)
		}
	}

	return out
}

// repoOf is the checkout whose branches a record is compared with: the main
// one, which outlives the worktree a record was written in.
func repoOf(t *target.Target) string { return cmp.Or(t.Layout.MainRoot, t.Layout.CheckoutRoot) }

// recordsOf is recs for a reply, each with how far the code in the
// repository at dir has moved since.
func recordsOf(ctx context.Context, dir string, recs []records.Record) []*f10v1.Record {
	if len(recs) == 0 {
		return nil
	}

	mover := records.NewMover(ctx, dir)
	out := make([]*f10v1.Record, len(recs))

	for i, r := range recs {
		out[i] = recordOf(r)
		moved := mover.Of(ctx, r)
		out[i].Moved, out[i].Note = movedOf(moved), records.Note(r, moved)
	}

	return out
}

//nolint:lostfield // List lifts the header's subject, task and place onto the record, and recordsOf sets Moved and Note
func recordOf(r records.Record) *f10v1.Record {
	kind := f10v1.RecordKind_RECORD_KIND_EXPLAIN
	if r.Kind == records.Audit {
		kind = f10v1.RecordKind_RECORD_KIND_AUDIT
	}

	return &f10v1.Record{
		Kind: kind, Name: r.Name, Subject: r.Subject, Title: r.Title,
		Written: timestamppb.New(r.Written),
		Size:    int32(min(r.Size, 1<<31-1)), //nolint:gosec // clamped
		Task:    r.Task, Paths: r.Paths, Branch: r.Branch, Commit: r.Commit,
		Uncommitted: r.Explain.Uncommitted, Asked: r.Explain.Asked,
		Session: r.Explain.Session, Agent: r.Explain.Agent, Paced: r.Explain.Mode == explain.ModePaced,
		Read: int32(r.Explain.Read), Beats: int32(r.Explain.Total), //nolint:gosec // counts of beats
		Base: r.Base, Reviewers: r.Reviewers,
		Bugs: counted(r.Bugs), Findings: counted(r.Findings),
	}
}

func counted(n *int) *int32 {
	if n == nil {
		return nil
	}

	out := int32(*n) //nolint:gosec // a count of findings

	return &out
}

func movedOf(m records.Moved) *f10v1.Moved {
	state := f10v1.MovedState_MOVED_STATE_UNKNOWN

	switch m.State {
	case records.Counted:
		state = f10v1.MovedState_MOVED_STATE_COUNTED
	case records.BranchGone:
		state = f10v1.MovedState_MOVED_STATE_BRANCH_GONE
	case records.Rewritten:
		state = f10v1.MovedState_MOVED_STATE_REWRITTEN
	case records.Unknown:
	}

	return &f10v1.Moved{
		State: state, Commits: int32(m.Commits), //nolint:gosec // a count of commits
		BranchGone: m.Gone, Against: m.Against, Reason: m.Reason,
	}
}
