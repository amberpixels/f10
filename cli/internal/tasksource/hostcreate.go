package tasksource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// MayPosted follows every failed comment: the tracker may have taken it
// before failing, so posting again could post it twice.
const MayPosted = "the comment may have been posted: check the task before running comment again"

// hostCreate makes the task an issue on the host. The status and the parent
// link are second writes, since each needs the new number. The issue exists
// by then, so a failed one is a warning and never a reason to create it
// again. A --set key names a GitHub issue field: its value is checked before
// the issue is created and written once it exists. On GitLab the keys
// GitLabFields maps go into the create. The After: base becomes a link
// once the issue exists, a linked issue on GitLab and blocked-by on GitHub.
// So a base the host will not link never loses the issue. Both hosts take
// the assignee and the milestone in the create. A key that names no field
// is dropped with a warning.
func hostCreate(
	ctx context.Context,
	warnTo io.Writer,
	t *target.Target,
	h hostops.Host,
	nt NewTask,
) (ref.Ref, string, error) {
	p := nt.Props

	status, unset, err := createStatus(ctx, h, p.Status)
	if err != nil {
		return ref.Ref{}, "", err
	}

	// GitLab's own keys become glab's flags, and the rest name issue fields
	gl, set, err := h.GitLabFields(p)
	if err != nil {
		return ref.Ref{}, "", err
	}

	// a field list that cannot be read stops no create: each pair then warns
	var fields hostops.FieldWrites

	list, unread := []forge.IssueField(nil), error(nil)
	if len(set) > 0 {
		list, unread = h.Fields(ctx)
	}

	if unread == nil {
		if fields, err = hostops.ResolveFields(set, list, true); err != nil {
			return ref.Ref{}, "", fmt.Errorf("%w; nothing was created", err)
		}
	}

	labels := p.Labels

	if p.Priority != "" {
		label := hostops.PriorityLabel(p.Priority, t.Effective.PriorityLabels)
		if label == "" {
			return ref.Ref{}, "", fmt.Errorf(
				"priority %s: tracker.priority in project.md maps no label to it", p.Priority)
		}

		labels = append(labels, label)
	}

	_, body, _ := strings.Cut(nt.Doc, "\n")

	p.Labels = labels
	issue := forge.NewIssue{
		Title: hostops.TaskTitle(nt.Doc), Body: strings.TrimSpace(body), Assignee: p.Assignee, Fields: gl,
	}
	issue.Type = h.FileKind(ctx, &p)
	issue.Labels = p.Labels

	// GitLab's milestone rides in gl
	if !h.GitLab() {
		issue.Milestone = p.Milestone
	}

	url, number, err := h.CreateIssue(ctx, issue)
	// gh checks its labels, and glab a milestone and an assignee, before
	// either writes, so running create again is safe
	if errors.Is(err, forge.ErrMissingLabel) || errors.Is(err, forge.ErrMissingValue) {
		return ref.Ref{}, "", err
	}

	if err != nil {
		return ref.Ref{}, "", fmt.Errorf("%w\n%s", err, MayExist)
	}

	r, err := t.Reference(ctx, number)
	if err != nil {
		return ref.Ref{}, "", fmt.Errorf("%s: %w\n%s", url, err, MayExist)
	}

	still := r.ID + " was still created"

	h.WarnFieldDrops(warnTo, fields, still)

	if unread != nil {
		ui.Warnf(warnTo, "%s was created, but --set %s was not set: %v; set it by hand",
			r.ID, strings.Join(set, ", "), unread)
	}

	if err := h.SetIssueFields(ctx, number, fields.Writes); err != nil {
		ui.Warnf(warnTo, "%s was created, but its fields %s were not set: %v; set them by hand",
			r.ID, strings.Join(fields.Keys, ", "), err)
	}

	h.WarnUntaken(ctx, warnTo, number, gl, still)

	switch after := nt.After; {
	case !linkable(after):
	case h.GitLab():
		if err := h.LinkIssue(ctx, number, after.Number); err != nil {
			ui.Warnf(warnTo, "%s was created, but not linked to %s: %v; its After: line still names %s",
				r.ID, after.ID, err, after.ID)
		}
	default:
		h.FollowAfter(ctx, warnTo, number, after.Number, "")
	}

	if status != nil {
		if err := h.SetIssueStatus(ctx, number, *status); err != nil {
			unset = err.Error()
		}
	}

	if unset != "" {
		ui.Warnf(warnTo, "%s was created, but its status was not set to %s: %s; set it by hand",
			r.ID, p.Status, unset)
	}

	if parent := nt.Parent; parent.Number != "" {
		if err := h.LinkParent(ctx, parent.Number, number); err != nil {
			ui.Warnf(warnTo, "%s was created, but not linked under %s: %v; "+
				"link it by hand, and `"+edition.CLI()+" task children %s` confirms it", r.ID, parent.ID, err, parent.ID)
		}
	}

	return r, url, nil
}

// createStatus is what a new issue's status asks for: the repository's status
// to set once the issue exists, or why none will be set, which the create
// then warns about. A new issue is open, so a status that closes it is
// refused, and so is a name a repository with statuses does not list.
func createStatus(ctx context.Context, h hostops.Host, name string) (*forge.PlanningStatus, string, error) {
	word := strings.ToLower(strings.TrimSpace(name))
	if word == "" || word == "open" || word == "opened" {
		return nil, "", nil
	}

	closes := fmt.Errorf("status %q: a new issue is open", name)

	list, err := h.Statuses(ctx)
	if err != nil {
		if word == "closed" || word == "close" || word == "done" {
			return nil, "", closes
		}

		if errors.Is(err, forge.ErrUnsupported) {
			return nil, h.Name + " issues here are open or closed", nil
		}

		return nil, "reading the issue statuses: " + err.Error(), nil
	}

	names := make([]string, 0, len(list))

	for _, s := range list {
		if !strings.EqualFold(s.Name, word) {
			names = append(names, s.Name)

			continue
		}

		if s.Closed {
			return nil, "", closes
		}

		return &s, "", nil
	}

	if word == "closed" || word == "close" {
		return nil, "", closes
	}

	return nil, "", fmt.Errorf("status %q: the repository's statuses are %s; nothing was created",
		name, strings.Join(names, ", "))
}
