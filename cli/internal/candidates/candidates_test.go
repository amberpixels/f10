package candidates

import (
	"slices"
	"strings"
	"testing"
)

func ids(cs []Candidate) string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}

	return strings.Join(out, " ")
}

var named = Config{Backlog: []string{"Todo"}, Deeper: []string{"Backlog"}}

func TestEachRuleAdmitsItsTasks(t *testing.T) {
	in := Input{
		Config: named,
		Rows: []Row{
			{ID: "A-1", Mine: true, Request: true, Started: true},
			{ID: "A-2", Taken: true, Request: true, Started: true},
			{ID: "A-3", Mine: true, Started: true},
			{ID: "A-4", Request: true, Started: true}, // a teammate's
			{ID: "A-5", Mine: true},                   // still an idea
		},
		Pool: []Task{
			{ID: "A-5", Status: "Todo", Mine: true},
			{ID: "A-6", Status: "todo", Unassigned: true},
			{ID: "A-7", Status: "Todo"},                   // a teammate's
			{ID: "A-4", Status: "Todo", Unassigned: true}, // a teammate's row holds it
			{ID: "A-8", Status: "Backlog", Unassigned: true, After: "A-1"},
			{ID: "A-9", Status: "Backlog", Unassigned: true, Parent: "A-3"},
			{ID: "A-10", Status: "Backlog", Unassigned: true, Mentions: []string{"A-99", "A-20"}},
			{ID: "A-11", Status: "Backlog", Unassigned: true, Mentions: []string{"A-99"}}, // tied to nothing open
			{ID: "A-12", Status: "In progress", Mine: true},
			{ID: "A-13", Status: "Done", Mine: true},
			{ID: "A-3", Status: "Todo", Mine: true}, // already admitted as started
		},
		Planned: []string{"A-20"},
		Out:     []string{"A-20"},
		Removed: map[string]string{"A-30": "not today", "A-6": "later"},
		Title:   func(id string) string { return map[string]string{"A-1": "Three quick repairs"}[id] },
	}

	p := Build(in)

	want := map[string]string{
		"A-1":  "open request|open PR",
		"A-2":  "open request|open PR, taken over",
		"A-3":  "started|in progress",
		"A-5":  "backlog|backlog",
		"A-6":  "backlog|backlog",
		"A-8":  "related|waits for Three quick repairs",
		"A-9":  "related|subtask of A-3",
		"A-10": "related|follow-up of A-20",
		"A-30": "removed|sent back",
	}

	if len(p.All) != len(want) {
		t.Errorf("pool = %s", ids(p.All))
	}

	for _, c := range p.All {
		if got := c.Rule + "|" + c.Why; got != want[c.ID] {
			t.Errorf("%s = %q, want %q", c.ID, got, want[c.ID])
		}
	}

	if c, _ := p.Holds("a-6"); !c.Removed || c.Reason != "later" {
		t.Errorf("a removed backlog task = %+v", c)
	}

	// f10 web's filters send these words (ts/web/src/views/pool.ts), so a
	// reason worded anew has to change there too
	for query, want := range map[string]string{"open PR": "A-1 A-2", "follow-up of": "A-10", "repairs quick": "A-1 A-8"} {
		if got := ids(p.Find(query, in.Title)); got != want {
			t.Errorf("find %q = %s, want %s", query, got, want)
		}
	}

	if c, _ := p.Holds("A-8"); c.Related != "A-1" {
		t.Errorf("related = %q", c.Related)
	}
}

func TestATrackerWithoutStatusesGoesByAssignee(t *testing.T) {
	p := Build(Input{
		Config: Config{BacklogMine: true, DeeperUnassigned: true},
		Rows:   []Row{{ID: "A-1", Mine: true, Request: true}},
		Pool: []Task{
			{ID: "A-2", Status: "OPEN", Mine: true},
			{ID: "A-3", Status: "OPEN", Unassigned: true},
			{ID: "A-4", Status: "OPEN", Unassigned: true, After: "A-1"},
			{ID: "A-5", Status: "OPEN"},
		},
	})

	if ids(p.All) != "A-1 A-2 A-4" {
		t.Errorf("pool = %s", ids(p.All))
	}
}

func TestAHiddenTaskComesBack(t *testing.T) {
	base := Input{Config: named, Pool: []Task{{ID: "A-1", Status: "Todo", Priority: "low", Mine: true}}}
	mark := Mark{Task: "a-1", Hidden: true, Status: "Todo", Priority: "low", Rule: RuleBacklog}

	cases := []struct {
		name   string
		change func(in *Input)
		hidden bool
	}{
		{"as it was", func(*Input) {}, true},
		{"its priority changed", func(in *Input) { in.Pool[0].Priority = "high" }, false},
		{"its status changed", func(in *Input) {
			in.Pool[0].Status = "Ready"
			in.Config.Backlog = []string{"Todo", "Ready"}
		}, false},
		{"a request opened", func(in *Input) {
			in.Rows = []Row{{ID: "A-1", Mine: true, Request: true, Status: "Todo", Priority: "low"}}
		}, false},
		{"the person brought it back", func(in *Input) {
			in.Marks = append(in.Marks, Mark{Task: "A-1"})
		}, false},
	}

	for _, c := range cases {
		in := base
		in.Pool = slices.Clone(base.Pool)
		in.Marks = []Mark{mark}
		c.change(&in)

		p := Build(in)
		if got := len(p.Hidden) == 1; got != c.hidden || len(p.All)+len(p.Hidden) != 1 {
			t.Errorf("%s: hidden = %v, pool = %s", c.name, got, ids(p.All))
		}
	}
}

func TestThePoolIsOrderedCappedAndSearched(t *testing.T) {
	in := Input{
		Config: Config{Backlog: []string{"Todo"}, Limit: 3},
		Rows:   []Row{{ID: "A-1", Mine: true, Request: true}},
		Pool: []Task{
			{ID: "A-2", Status: "Todo", Mine: true},
			{ID: "A-3", Status: "Todo", Mine: true, Priority: "low"},
			{ID: "A-4", Status: "Todo", Mine: true, Priority: "urgent"},
			{ID: "A-5", Status: "Todo", Mine: true, Priority: "high"},
		},
		// the row with a request is closest to done, and the rest keep their order
		Order: func(ids []string) []string {
			out := slices.Clone(ids)
			slices.SortStableFunc(out, func(a, b string) int {
				return map[bool]int{true: 0, false: 1}[a == "A-1"] - map[bool]int{true: 0, false: 1}[b == "A-1"]
			})

			return out
		},
		Marks: []Mark{{Task: "A-5", Hidden: true, Status: "Todo", Priority: "high", Rule: RuleBacklog}},
		Title: func(id string) string { return map[string]string{"A-2": "Rename the exporter"}[id] },
	}

	p := Build(in)
	if ids(p.Listed) != "A-1 A-4 A-3" || p.More != 1 || ids(p.Hidden) != "A-5" {
		t.Errorf("listed = %s, %d more, hidden = %s", ids(p.Listed), p.More, ids(p.Hidden))
	}

	// a search reaches past the cap and into the hidden ones
	for query, want := range map[string]string{"exporter": "A-2", "a-5": "A-5", "urgent": "A-4", "": ""} {
		if got := ids(p.Find(query, in.Title)); got != want {
			t.Errorf("find %q = %s, want %s", query, got, want)
		}
	}
}

func TestSettleTakesTheDeclaredStatusesElseTheTrackersDefault(t *testing.T) {
	github := map[string]string{"Draft": "backlog", "Later": "backlog", "Next up": "planned", "Doing": "started"}

	words, deeper := strings.Join(DefaultBacklog, " "), strings.Join(DefaultDeeper, " ")
	none := []string{}

	cases := []struct {
		name       string
		declared   Declared
		statuses   []string
		byCategory map[string]string
		backlog    string
		deeper     string
		mine       bool
		unassigned bool
		notes      int
	}{
		{
			name: "both declared", declared: Declared{Backlog: []string{"Ready"}, Deeper: []string{"Doing"}, Limit: 20},
			statuses: []string{"Ready", "Doing"}, backlog: "Ready", deeper: "Doing",
		},
		{
			name: "declared, never seen", declared: Declared{Backlog: []string{"Selected"}, Deeper: none},
			statuses: []string{"Ready"}, backlog: "Selected", notes: 1,
		},
		{
			name: "deeper alone keeps the backlog's words", declared: Declared{Deeper: []string{"Later"}},
			statuses: []string{"To Do", "Later"}, backlog: words, deeper: "Later",
		},
		{
			name:     "a status named for one list leaves the other's default",
			declared: Declared{Deeper: []string{"next"}},
			statuses: []string{"Next"},
			backlog:  "Todo To do Ready Up next",
			deeper:   "next",
		},
		{
			name: "backlog alone keeps the deeper category", declared: Declared{Backlog: []string{"Doing"}},
			statuses: []string{"Doing", "Draft"}, byCategory: github, backlog: "Doing", deeper: "Draft Later",
		},
		{
			name: "an empty list is off", declared: Declared{Deeper: none},
			statuses: []string{"To Do"}, backlog: words,
		},
		{
			name: "deeper alone where tasks are open or closed", declared: Declared{Deeper: []string{"Later"}},
			statuses: []string{"OPEN"}, deeper: "Later", mine: true,
		},
		{
			name: "an empty list where tasks are open or closed", declared: Declared{Backlog: none},
			statuses: []string{"OPEN"}, unassigned: true,
		},
		{
			name: "github, by category", statuses: []string{"Next up", "Draft"}, byCategory: github,
			backlog: "Next up", deeper: "Draft Later",
		},
		{name: "a driver's words", statuses: []string{"To Do", "Blocked"}, backlog: words, deeper: deeper},
		{name: "open or closed", statuses: []string{"OPEN", "opened", ""}, mine: true, unassigned: true},
	}

	for _, c := range cases {
		got := Settle(c.declared, c.statuses, c.byCategory)
		if strings.Join(got.Backlog, " ") != c.backlog || strings.Join(got.Deeper, " ") != c.deeper ||
			got.BacklogMine != c.mine || got.DeeperUnassigned != c.unassigned || len(got.Notes) != c.notes {
			t.Errorf("%s: %+v", c.name, got)
		}
	}

	if got := Settle(Declared{Limit: 20}, nil, nil).Limit; got != 20 {
		t.Errorf("limit = %d", got)
	}

	if got := Settle(Declared{}, nil, nil).Limit; got != DefaultLimit {
		t.Errorf("default limit = %d", got)
	}
}

// What can be started now is neither begun, put off, sent back nor hidden, and
// waits for nothing unfinished.
func TestStartable(t *testing.T) {
	todo := func(id, after string) Task { return Task{ID: id, Status: "Todo", Mine: true, After: after} }
	in := Input{
		Config: named,
		Rows: []Row{
			{ID: "A-1", Mine: true, Request: true, Started: true},
			{ID: "A-2", Mine: true, Started: true},
			{ID: "A-3", Request: true, Started: true}, // a teammate's
			{ID: "A-5", Mine: true, Request: true},    // landed, on a board read before that
		},
		Pool: []Task{
			todo("B-1", "a-1"),  // after an open request
			todo("B-2", "A-20"), // after one on the table
			todo("B-3", "B-4"),  // after one nobody began
			todo("B-4", ""),
			todo("B-5", "A-5"),  // after one that landed
			todo("B-6", "A-99"), // after one nobody knows
			todo("B-7", "A-3"),
			todo("B-8", "A-30"), // after a bundle's member
			todo("B-9", ""),
			todo("B-10", ""),
			todo("B-11", ""),
			todo("B-12", "B-13"),
			{ID: "B-13", Status: "Done", Mine: true},
		},
		Planned: []string{"A-20"},
		Out:     []string{"A-20", "A-5", "A-30"},
		Riders:  []string{"A-30"},
		PutOff:  []PutOff{{ID: "B-9"}},
		Removed: map[string]string{"B-10": ""},
		Marks:   []Mark{{Task: "B-11", Hidden: true, Status: "Todo", Rule: RuleBacklog}},
	}

	p := Build(in)
	if got := ids(p.Startable(10)); got != "B-4 B-5 B-6 B-12" {
		t.Errorf("startable = %s, of %s", got, ids(p.All))
	}

	if got := ids(p.Startable(2)); got != "B-4 B-5" {
		t.Errorf("the first two = %s", got)
	}
}
