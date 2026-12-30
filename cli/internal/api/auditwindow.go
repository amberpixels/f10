package api

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/auditmap"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/start"
)

// How many of a window's tasks and areas a reply carries, beside their totals.
const (
	windowTasks = 50
	windowAreas = 8
)

var auditFroms = map[string]f10v1.AuditFrom{
	auditmap.FromAudit: f10v1.AuditFrom_AUDIT_FROM_LAST_AUDIT,
	auditmap.FromTag:   f10v1.AuditFrom_AUDIT_FROM_LAST_TAG,
	auditmap.FromRef:   f10v1.AuditFrom_AUDIT_FROM_REF,
	auditmap.FromDate:  f10v1.AuditFrom_AUDIT_FROM_DATE,
	auditmap.FromStart: f10v1.AuditFrom_AUDIT_FROM_START,
}

// GetAuditWindow reads at the commit an audit would start at, which is not
// always the one the main checkout has checked out.
func (s *recordService) GetAuditWindow(
	ctx context.Context,
	req *connect.Request[f10v1.GetAuditWindowRequest],
) (*connect.Response[f10v1.GetAuditWindowResponse], error) {
	m := req.Msg
	ctx, caller := withCaller(ctx, req, m.GetCaller())

	w, err := auditmap.ParseWindow(m.GetWindow())
	if err != nil {
		return nil, invalid(err.Error())
	}

	t, err := callerTarget(ctx, s.sup, m.GetProject(), caller, "audit")
	if err != nil {
		return nil, err
	}

	src, err := start.SkillBase(ctx, t)
	if err != nil {
		return nil, err
	}

	span, err := auditmap.Settle(ctx, src, t.Layout.StorageRoot, w)
	if err != nil {
		return nil, invalid(err.Error())
	}

	out := &f10v1.GetAuditWindowResponse{
		From: auditFroms[span.From], Start: span.Start, Base: span.Base, Head: span.Head, Note: span.Note,
		Commits: int32(span.Commits), //nolint:gosec // a count of commits
	}

	if span.Commits == 0 {
		return connect.NewResponse(out), nil
	}

	held, err := auditmap.Of(ctx, src, span.Range)
	if err != nil {
		return nil, err
	}

	fillWindow(ctx, out, held, ledger.Where(ctx, src.Dir).Project)

	return connect.NewResponse(out), nil
}

//nolint:gosec // counts of tasks, commits and lines
func fillWindow(ctx context.Context, out *f10v1.GetAuditWindowResponse, m *auditmap.Map, project string) {
	out.Upkeep, out.TasksTotal, out.AreasTotal = int32(len(m.Upkeep)), int32(len(m.Tasks)), int32(len(m.Churn))

	ids := make([]string, 0, len(m.Tasks))
	for _, t := range m.Tasks {
		ids = append(ids, t.ID)
	}

	// the newest numbers first
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(b, a))
	})
	ids = ids[:min(len(ids), windowTasks)]

	refs := ledger.LookupRefs(ctx, project, ids)
	for _, id := range ids {
		r := refs[id]
		out.Tasks = append(out.Tasks, &f10v1.TaskRef{Id: id, Title: r.Title, Url: r.URL, ApiUrl: r.APIURL})
	}

	for _, c := range m.Churn[:min(len(m.Churn), windowAreas)] {
		out.Areas = append(out.Areas, &f10v1.AuditArea{
			Dir: c.Dir, Added: int32(c.Added), Deleted: int32(c.Deleted), Commits: int32(c.Commits),
		})
	}

	if m.Ledger {
		out.Pain = m.Pain.Lines()
	}
}
