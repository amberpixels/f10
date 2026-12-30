package explainrun

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// sameWords says two framings ask one question, whatever the case and spacing.
func sameWords(a, b string) bool {
	fold := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

	return fold(a) == fold(b)
}

// current is the newest saved explain that still answers this question about
// m, nil for none. One it cannot be sure of is not offered.
func current(ctx context.Context, root storage.Root, main string, m material, asked string) (*records.Record, error) {
	recs, err := records.List(root, records.Filter{Kind: records.Explain})
	if err != nil {
		return nil, err
	}

	var mover *records.Mover

	for _, r := range recs {
		if !m.isAbout(r) || !sameWords(r.Explain.Asked, asked) || r.Explain.Uncommitted {
			continue
		}

		if m.tree {
			if changed, err := dirty(ctx, m.dir, r.Paths); err != nil || changed {
				continue
			}
		}

		if m.given != "" && r.Explain.Given != "" {
			if m.given == r.Explain.Given {
				return &r, nil
			}

			continue
		}

		if mover == nil {
			mover = records.NewMover(ctx, main)
		}

		if got := mover.Of(ctx, r); got.State == records.Counted && got.Commits == 0 {
			return &r, nil
		}
	}

	return nil, nil //nolint:nilnil // none is a normal answer
}

// isAbout says r explains m's subject. An explain written in a session names
// it only by its task, its paths or its words.
func (m material) isAbout(r records.Record) bool {
	if r.Explain.About != "" {
		return strings.EqualFold(r.Explain.About, m.about)
	}

	kind, what, _ := strings.Cut(m.about, " ")

	switch kind {
	case "task":
		// a request's explain names its task too, and is about the request
		return strings.EqualFold(r.Task, what) && len(r.Paths) == 0 && requestOf(r.Subject) == 0
	case "request":
		return strconv.Itoa(requestOf(r.Subject)) == what
	case "path":
		return slices.Equal(r.Paths, []string{what}) && sameWords(r.Subject, what)
	case "text":
		return sameWords(r.Subject, what)
	}

	return false
}

// requestOf is the request a session's explain opens its subject with, as the
// explain step words it (`PR #12: retry uploads`), 0 for none.
func requestOf(subject string) int {
	_, rest, ok := strings.Cut(subject, "PR #")
	if !ok || !strings.HasPrefix(subject, "PR #") {
		return 0
	}

	digits := rest[:len(rest)-len(strings.TrimLeft(rest, "0123456789"))]
	n, _ := strconv.Atoi(digits)

	return n
}
