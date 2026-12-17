package stack

import (
	"context"

	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
)

// RememberRefsFor records refs as this project's; it never fails its caller.
func RememberRefsFor(ctx context.Context, t *target.Target, refs ...ledger.TaskRef) {
	if len(refs) == 0 {
		return
	}

	ledger.RememberRefs(ctx, t.RefProject(ctx), refs...)
}

func ChildRefs(rows []ChildRow) []ledger.TaskRef {
	refs := make([]ledger.TaskRef, 0, len(rows))
	for _, r := range rows {
		refs = append(refs, ledger.TaskRef{
			ID:     r.ID,
			Title:  tasktitle.Clean(r.Title, r.ID),
			URL:    r.URL,
			APIURL: r.APIURL,
		})
	}

	return refs
}

// KnownURL is the url f10 recorded for id in the project at dir when it
// created or read the task. It makes no tracker call, so it is empty when
// none is recorded.
func KnownURL(ctx context.Context, dir, id, cmdName string) string {
	t, err := target.At(ctx, dir, true, cmdName)
	if err != nil {
		return ""
	}

	r, err := t.Reference(ctx, id)
	if err != nil {
		return ""
	}

	return ledger.LookupRefs(ctx, t.RefProject(ctx), []string{r.ID})[r.ID].URL
}
