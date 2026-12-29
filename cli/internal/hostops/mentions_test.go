package hostops

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
)

func TestMentionsInReadsEveryIDButTheAfterLine(t *testing.T) {
	body := "Follow-up of FT-12, see also ft-12 and #30.\n" +
		"Background: https://github.com/acme/widgets/issues/44\n" +
		"A colour like &#39; or a path a/#5 is no task.\n\n" +
		"After: FT-9\n"

	if got := strings.Join(MentionsIn(body, "FT", true), " "); got != "FT-12 FT-30 FT-44" {
		t.Errorf("host issues: %s", got)
	}

	// a driver's tracker names a task by its id alone
	if got := strings.Join(MentionsIn(body, "FT", false), " "); got != "FT-12" {
		t.Errorf("a driver: %s", got)
	}
}

func TestSettleLinksWritesIDsInTheProjectsFormat(t *testing.T) {
	rows := SettleLinks([]Row{
		{ID: "FT-7", Parent: "3", Body: "Part of FT-3, like FT-7 itself and #8"},
		{ID: "FT-8", Parent: "FT-3", Mentions: []string{"9", "FT-9", "#10"}},
	}, "FT", true)

	if rows[0].Parent != "FT-3" || strings.Join(rows[0].Mentions, " ") != "FT-3 FT-8" {
		t.Errorf("first = %+v", rows[0])
	}

	if rows[1].Parent != "FT-3" || strings.Join(rows[1].Mentions, " ") != "FT-9 FT-10" {
		t.Errorf("second = %+v", rows[1])
	}
}

// An issue's status name is its status word only while the issue is open,
// the status is in an open category, and the name cannot read as closed.
func TestStatusWordNeverReadsAnOpenIssueAsClosed(t *testing.T) {
	cases := []struct {
		name string
		iss  forge.Issue
		want string
	}{
		{"an open status", forge.Issue{State: "OPEN", Status: "Todo", StatusOpen: true}, "Todo"},
		{"no status", forge.Issue{State: "OPEN"}, "OPEN"},
		{"a closed category on an open issue", forge.Issue{State: "OPEN", Status: "Shipped"}, "OPEN"},
		{"an open status named like a close", forge.Issue{State: "OPEN", Status: "Resolved", StatusOpen: true}, "OPEN"},
		{"a closed issue", forge.Issue{State: "CLOSED", Status: "Todo", StatusOpen: true}, "CLOSED"},
	}

	for _, c := range cases {
		if got := statusWord(c.iss); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
