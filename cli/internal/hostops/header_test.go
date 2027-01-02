package hostops_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/hostops"
)

// The priority is the tracker's own word, in the contract's vocabulary
// where it can be, else the one the project's labels map to.
func TestHeaderPriorityAndStatus(t *testing.T) {
	t.Parallel()

	labels := map[string]string{"p1": "high"}

	for name, c := range map[string]struct {
		doc              string
		driver           bool
		priority, status string
	}{
		"a host's label":    {"OPEN · P1, ui · created 2026-10-01", false, "high", ""},
		"a host's field":    {"OPEN · created 2026-10-01\n\nfields · Priority: Urgent", false, "urgent", ""},
		"an issue's status": {"OPEN · ui · status: In progress · created 2026-10-01", false, "", "In progress"},
		"a task in a file":  {"OPEN · priority: low · created 2026-10-01", false, "low", ""},
		"a driver's":        {"Status: Doing\nPriority: HIGH", true, "high", ""},
		"a driver's own":    {"Status: Doing\nPriority: P0", true, "P0", ""},
		"none":              {"OPEN · created 2026-10-01\n\nPriority: low is fine", false, "", ""},
	} {
		h := hostops.ReadHeader("# FT-1: Sort\n\n"+c.doc+"\n\nWords.", c.driver)
		if got := hostops.PriorityOf(h, labels); got != c.priority || h.Status != c.status {
			t.Errorf("%s: priority %q, status %q; want %q, %q", name, got, h.Status, c.priority, c.status)
		}
	}
}

func TestReadHeader(t *testing.T) {
	t.Parallel()

	const (
		title = "# FT-1: Sort\n\n"
		url   = "https://x.io/FT-1"
	)

	for _, c := range []struct {
		name, doc string
		driver    bool
		want      string // state|url|labels|created|properties
		text      string
	}{
		{
			"a host's issue", title + "OPEN · bug, ui · kind: bug · created 2026-10-01 (stale: older than 3w) · " + url + "\n\nWords.\n",
			false, "OPEN|" + url + "|bug,ui|2026-10-01|Kind=bug", "Words.",
		},
		{
			"an issue's fields, a value with the dot in it", title + "OPEN · created 2026-10-01 · " + url + "\n\nfields · Priority: High · Area: a · b\n\nWords.",
			false, "OPEN|" + url + "||2026-10-01|Priority=High;Area=a · b", "Words.",
		},
		{
			"a host's text that opens with names and values", title + "OPEN · created 2026-10-01 · " + url + "\n\nBrowser: Safari\nVersion: 17\n",
			false, "OPEN|" + url + "||2026-10-01|", "Browser: Safari\nVersion: 17",
		},
		{
			"a driver's block", title + url + "\n\nStatus: In Progress\nPriority: High\nLabels: a, b\nRepo PR: https://x.io/pull/2\n\nBody: here.\n",
			true, "In Progress|" + url + "|a,b||Priority=High;Repo PR=https://x.io/pull/2", "Body: here.",
		},
		{
			"a long value", title + url + "\n\nStatus: Open\nSummary: " + strings.Repeat("long ", 80) + "end\nTier: b\n\nWords.",
			true, "Open|" + url + "|||Summary=" + strings.Repeat("long ", 80) + "end;Tier=b", "Words.",
		},
		{
			"a line break in a value keeps what came before it", title + url + "\n\nStatus: Open\nTier: b\nSummary: one\nand more\nZone: c\n\nWords.",
			true, "Open|" + url + "|||Tier=b;Summary=one", "and more\nZone: c\n\nWords.",
		},
		{
			"a driver's status line, then its block", title + url + "\n\nOpen · created 2026-10-01\n\nTier: b\nZone: c\n\nWords.",
			true, "Open|" + url + "||2026-10-01|Tier=b;Zone=c", "Words.",
		},
		{
			"a driver's status line with items of its own",
			title + url + "\n\nIn Progress · High · Mara · Tier: b · created 2026-10-01\n\nWords.",
			true, "In Progress|" + url + "||2026-10-01|Tier=b;Other=High, Mara", "Words.",
		},
		{"a status alone", title + url + "\n\nStatus: Open\n\nWords.", true, "Open|" + url + "|||", "Words."},
		{"one sentence with a colon", title + url + "\n\nNote: read this first.\n\nWords.", true, "|" + url + "|||", "Note: read this first.\n\nWords."},
		{"the After: line is the text's", title + url + "\n\nStatus: Open\nTier: b\nAfter: FT-2\n", true, "Open|" + url + "|||Tier=b", "After: FT-2"},
		{"a dot in the text", title + url + "\n\nFirst.\n\nA · b · c\n", true, "|" + url + "|||", "First.\n\nA · b · c"},
		{"a file's task", title + "PLANNED · milestone: v2 · file:///x/FT-1.md\n\nWords.", false, "PLANNED|file:///x/FT-1.md|||Milestone=v2", "Words."},
		{"no header at all", "Fix the retry\n\nMore.", true, "||||", "Fix the retry\n\nMore."},
		{"a title alone", "# FT-1: Sort", true, "||||", ""},
	} {
		h := hostops.ReadHeader(c.doc, c.driver)

		var created string
		if !h.Created.IsZero() {
			created = h.Created.Format(time.DateOnly)
		}

		props := make([]string, len(h.Properties))
		for i, p := range h.Properties {
			props[i] = p.Name + "=" + p.Value
		}

		got := fmt.Sprintf(
			"%s|%s|%s|%s|%s",
			h.State,
			h.URL,
			strings.Join(h.Labels, ","),
			created,
			strings.Join(props, ";"),
		)
		if got != c.want || h.Text != c.text {
			t.Errorf("%s:\n got %s\n  %q\nwant %s\n  %q", c.name, got, h.Text, c.want, c.text)
		}
	}
}
