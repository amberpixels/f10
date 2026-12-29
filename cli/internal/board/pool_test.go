package board

import (
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// What the pool's read asks for: the statuses the project names, else the
// default words on a tracker with statuses of its own, else every open task.
func TestPoolStatuses(t *testing.T) {
	named := []lookaround.Task{{Status: "To Do"}, {Status: "Blocked"}}
	plain := []lookaround.Task{{Status: "OPEN"}, {Status: "opened"}, {}}

	cases := []struct {
		name     string
		declared facts.Candidates
		listed   []lookaround.Task
		want     string
	}{
		{"declared", facts.Candidates{Backlog: []string{"Ready"}, Deeper: []string{"Icebox"}}, plain, "Ready|Icebox"},
		{"a tracker with statuses", facts.Candidates{}, named, "Todo|To do|Ready|Up next|Next|Backlog|Later|Icebox"},
		{
			"one list declared, a tracker with statuses",
			facts.Candidates{Deeper: []string{"Later"}},
			named,
			"Todo|To do|Ready|Up next|Next|Later",
		},
		{"one list declared, open or closed", facts.Candidates{Deeper: []string{"Later"}}, plain, ""},
		{"one list off", facts.Candidates{Backlog: []string{"Ready"}, Deeper: []string{}}, named, "Ready"},
		{"open or closed", facts.Candidates{}, plain, ""},
		{"nothing listed", facts.Candidates{}, nil, ""},
	}

	for _, c := range cases {
		if got := strings.Join(poolStatuses(c.declared, c.listed, false), "|"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A driver whose first page shows only open tasks is still asked for the
// status the project named, and with none named it gives its list.
func TestPoolStatusesOfADriver(t *testing.T) {
	plain := []lookaround.Task{{Status: "Open"}}

	got := strings.Join(poolStatuses(facts.Candidates{Backlog: []string{"Selected"}}, plain, true), "|")
	if got != "Selected|Backlog|Later|Icebox" {
		t.Errorf("one list named: %q", got)
	}

	if got := poolStatuses(facts.Candidates{}, plain, true); got != nil {
		t.Errorf("none named: %q", got)
	}
}

func TestPoolTasksCarryTheirLinks(t *testing.T) {
	got := PoolTasks([]hostops.Row{
		{
			ID: "FT-7", Title: "Add the index", Status: "Todo", StatusKey: "planned", After: "5", Parent: "FT-3",
			Mentions: []string{"FT-9"},
		},
	}, "FT")

	one := got[0]
	if one.ID != "FT-7" || one.After != "FT-5" || one.Parent != "FT-3" || one.Mentions[0] != "FT-9" ||
		one.Category != "planned" {
		t.Errorf("task = %+v", one)
	}
}
