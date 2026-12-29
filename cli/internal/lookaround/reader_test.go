package lookaround

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
)

// The reader's tracker name is learned from the requests their login
// authored, and never where two names or two authors leave a doubt.
func TestReaderIsLearnedFromTheirRequests(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	task := func(id, assignee string) Task { return Task{ID: id, Title: "Task " + id, Assignee: assignee} }
	pr := func(n int, id, author string) PR {
		return PR{Number: n, Title: id + ": x", Status: forge.Open, Author: author, Head: id + "/x"}
	}

	// FT-1 has the reader's request, FT-2 is their backlog and FT-3 a teammate's
	tasks := []Task{task("FT-1", "Ana Lima"), task("FT-2", "Ana Lima"), task("FT-3", "Ben Kay")}
	prs := []PR{pr(11, "FT-1", "ana-l"), pr(13, "FT-3", "benk")}

	for _, c := range []struct {
		name         string
		tasks        []Task
		prs          []PR
		people       []Person
		assignees    string
		wantName     string
		own, theirs  string
		wantUnsettle bool
	}{
		{name: "one name", tasks: tasks, prs: prs, wantName: "Ana Lima", own: "FT-1 FT-2", theirs: "FT-3"},
		{
			name: "a teammate's task the reader helped on is told apart", tasks: append(tasks, task("FT-4", "Ben Kay")),
			prs:      append(prs, pr(14, "FT-4", "ana-l")),
			wantName: "Ana Lima", own: "FT-1 FT-2 FT-4", theirs: "FT-3",
		},
		{
			name: "another login authored under the name", tasks: append(tasks, task("FT-4", "Ana Lima")),
			prs: append(prs, pr(14, "FT-4", "benk")), own: "FT-1", theirs: "FT-3", wantUnsettle: true,
		},
		{
			name: "two names left", tasks: append(tasks, task("FT-4", "Cat Moe")),
			prs: append(prs, pr(14, "FT-4", "ana-l")), own: "FT-1 FT-4", theirs: "FT-3", wantUnsettle: true,
		},
		{name: "no request of the reader's", tasks: tasks, prs: prs[1:], theirs: "FT-3", wantUnsettle: true},
		{
			name: "the map names the reader", tasks: tasks, prs: prs,
			people:   []Person{{Name: "Ana", Tracker: "A. Lima", Host: "ana-l"}},
			wantName: "A. Lima", own: "FT-1", theirs: "FT-2 FT-3",
		},
		{
			name: "an entry that names the reader by email alone", tasks: tasks, prs: prs,
			people:   []Person{{Name: "Ana", Tracker: "Ana Lima", Emails: []string{"ana@x.example"}}},
			wantName: "Ana Lima", own: "FT-1 FT-2", theirs: "FT-3",
		},
		{
			// facts saved before the tracker's kind was kept settle nothing by the login
			name: "an older saved board", tasks: tasks, prs: prs[1:], assignees: "", theirs: "FT-3", wantUnsettle: true,
		},
		{
			name: "the map gives the name to its owner", tasks: tasks, prs: prs,
			people: []Person{{Name: "Zed", Tracker: "Ana Lima"}}, theirs: "FT-1 FT-2 FT-3", wantUnsettle: true,
		},
		{
			name: "a tracker of logins teaches no name", tasks: []Task{task("FT-1", "benk"), task("FT-2", "benk"), task("FT-3", "ana-l")},
			prs: prs[:1], assignees: AssigneeLogins, own: "FT-1 FT-3", theirs: "FT-2",
		},
	} {
		b := Derive(Facts{
			Prefix:    "FT",
			Viewer:    "ana-l",
			Email:     "ana@x.example",
			Assignees: c.assignees,
			Tasks:     c.tasks,
			PRs:       c.prs,
			People:    c.people,
		}, now, now.Add(-time.Hour))

		var own, theirs []string

		for _, r := range b.Rows {
			if r.Own {
				own = append(own, r.Key)
			}

			if r.Theirs {
				theirs = append(theirs, r.Key)
			}

			if p := r.Progress; p != nil && p.Mover == MoverPerson && p.Who == r.Who.Person && p.Viewer != r.Own {
				t.Errorf("%s: %s's move says viewer %v, own %v", c.name, r.Key, p.Viewer, r.Own)
			}
		}

		slices.Sort(own)
		slices.Sort(theirs)

		if b.Reader.Name != c.wantName || b.Reader.Settled == c.wantUnsettle ||
			strings.Join(own, " ") != c.own || strings.Join(theirs, " ") != c.theirs {
			t.Errorf("%s: reader %+v, own %v, theirs %v", c.name, b.Reader, own, theirs)
		}
	}
}
