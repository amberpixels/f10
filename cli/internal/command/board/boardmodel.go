package board

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/lookaround"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// A BoardModel is what a renderer draws. board.html builds the same model in
// JavaScript; the JSON tags are the parity test's contract.
type BoardModel struct {
	Header string      `json:"header,omitempty"`
	Notes  []boardNote `json:"notes"`
	Empty  string      `json:"empty,omitempty"`
	Rows   []BoardLine `json:"rows"`
	Quiet  string      `json:"quiet,omitempty"`
}

type boardNote struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Stale says a failed source's rows come from an earlier read, and how
	// long before this board that read ran
	Stale string `json:"stale,omitempty"`
}

type BoardLine struct {
	Group       string    `json:"group"`
	Key         string    `json:"key"`
	URL         string    `json:"url,omitempty"`
	Stage       string    `json:"stage"`
	StageFrom   string    `json:"stage_from"`
	Word        string    `json:"word,omitempty"` // the stage in words, where it is a step of the task's road
	Title       string    `json:"title,omitempty"`
	Size        string    `json:"size,omitempty"` // how big the work is, empty when not known
	PR          int       `json:"pr,omitempty"`
	PRURL       string    `json:"pr_url,omitempty"`
	Parts       []boardPR `json:"parts,omitempty"` // a feed row's task's other requests overlapping PR
	Who         string    `json:"who,omitempty"`
	BranchLeft  bool      `json:"branch_left,omitempty"` // a merged row's branch outlived its worktree
	Text        string    `json:"text,omitempty"`        // an open PR's description behind its head
	Next        string    `json:"next,omitempty"`
	NextCommand bool      `json:"next_command,omitempty"`
}

type boardPR struct {
	Number int    `json:"number"`
	URL    string `json:"url,omitempty"`
}

// BoardLines reduces the board to its model. The feed skips its local
// source on purpose, so a skip there is no note; a local-only checkout
// notes its host alone.
//
//nolint:lostfield // a reduction by design
func BoardLines(b lookaround.Board) BoardModel {
	m := BoardModel{Notes: []boardNote{}, Rows: []BoardLine{}}
	feed := b.View == lookaround.ViewFeed

	for _, s := range b.Sources {
		switch {
		case s.Skipped && slices.Contains(s.Notes, lookaround.NoteLocalOnly):
			m.Notes = append(m.Notes, boardNote{Name: s.Name, Status: lookaround.NoteLocalOnly})
		case s.Skipped && (feed || b.Project.LocalOnly):
		case s.Skipped:
			m.Notes = append(m.Notes, boardNote{Name: s.Name, Status: "skipped"})
		case !s.OK:
			n := boardNote{Name: s.Name, Status: "failed", Error: s.Error}
			if s.Stale && s.ReadAt != nil {
				n.Stale = "showing what it read " + textx.Age(b.GeneratedAt, *s.ReadAt) + " earlier"
			}

			m.Notes = append(m.Notes, n)
		}
	}

	if feed {
		return feedLines(b, m)
	}

	if len(b.Rows) == 0 {
		m.Empty = "nothing in flight, nothing next, nothing done since " + localDate(b.Window.Since)

		return m
	}

	for _, r := range b.Rows {
		m.Rows = append(m.Rows, lineOf(r))
	}

	return m
}

// stageWord is what is true now of a row that stands at a step of its road.
// Any other stage, such as blocked, says more than the step would.
func stageWord(r lookaround.Row) string {
	switch r.Stage {
	case lookaround.StagePlanning, lookaround.StagePlanned, lookaround.StageImplementing, lookaround.StagePROpen,
		lookaround.StageInReview, lookaround.StageReady:
		if r.Progress != nil {
			return state.Inline(r.Progress.Word)
		}
	}

	return ""
}

func lineOf(r lookaround.Row) BoardLine {
	line := BoardLine{
		Group:      lookaround.StateGroup(r),
		Key:        r.Key,
		URL:        rowURL(r),
		Stage:      r.Stage,
		StageFrom:  r.StageFrom,
		Word:       stageWord(r),
		Size:       r.Size,
		Who:        boardWho(r),
		BranchLeft: r.Where.BranchLeft,
	}

	if r.Task != nil {
		line.Title = r.Task.Title
	} else if r.Where.PR != nil {
		line.Title = TitleAfterKey(r.Where.PR.Title, r.Key)
	}

	if r.Where.PR != nil {
		line.PR, line.PRURL, line.Text = r.Where.PR.Number, r.Where.PR.URL, r.Where.PR.Text
	}

	if r.Next.Command != "" {
		line.Next, line.NextCommand = r.Next.Command, true
	} else {
		line.Next = r.Next.Text
	}

	// a step under way says since when
	if p := r.Progress; p != nil && !p.Since.IsZero() && r.Next.Text == p.Move {
		line.Next = drivestore.Doing{Text: p.Move, Since: p.Since, SlowAt: p.SlowAt, Look: p.Look}.SlowLine(time.Now())
	}

	return line
}

//nolint:lostfield // a reduction by design
func feedLines(b lookaround.Board, m BoardModel) BoardModel {
	m.Header = windowLabel(b.Window)

	var rows []lookaround.FeedRow

	if b.Feed != nil {
		rows = b.Feed.Rows

		if q := b.Feed.Quiet; q.Count > 0 {
			m.Quiet = lookaround.Plural(q.Count, "open request") +
				" with no commits, reviews or status changes in the window"
			if !q.Oldest.IsZero() {
				m.Quiet += ", the oldest opened " + localDate(q.Oldest)
			}
		}
	}

	if len(rows) == 0 {
		m.Empty = "no activity in the window"

		return m
	}

	for _, r := range rows {
		m.Rows = append(m.Rows, feedLine(r))
	}

	return m
}

func feedLine(r lookaround.FeedRow) BoardLine {
	line := BoardLine{
		Group:     strings.ReplaceAll(r.Group, "-", " "),
		Key:       r.Key,
		Stage:     r.Group,
		StageFrom: r.From,
		Next:      r.Summary,
	}

	switch {
	case r.Abandoned:
		line.Stage = lookaround.StageAbandoned
	case r.Group == lookaround.GroupNewTasks:
		line.Stage = "new"
	}

	if r.Task != nil {
		line.Title, line.URL = r.Task.Title, r.Task.URL
	}

	if r.PR != nil {
		line.PR, line.PRURL = r.PR.Number, r.PR.URL
		line.URL = cmp.Or(line.URL, r.PR.URL)

		if line.Title == "" {
			line.Title = TitleAfterKey(r.PR.Title, r.Key)
		}
	}

	for _, p := range r.Related {
		if p.Relation == lookaround.RelationPart {
			line.Parts = append(line.Parts, boardPR{p.Number, p.URL})
		}
	}

	switch {
	case r.Who.Author != "":
		line.Who = r.Who.Author
	case len(r.Who.Assignees) > 0:
		line.Who = r.Who.Assignees[0]
	}

	if r.Owes != "" {
		line.Next += ", " + r.Owes + " owes the next move"
	}

	return line
}

func windowLabel(w lookaround.Window) string {
	from := localDate(w.Since)
	label := cmp.Or(w.Chosen, "since") + " · " + from

	if !w.End.IsZero() {
		if to := localDate(w.End.Add(-time.Second)); to != from {
			label += " to " + to
		}
	}

	if w.Fallback {
		label += " (no activity today)"
	}

	return label
}

func localDate(t time.Time) string { return t.Local().Format(time.DateOnly) }

// TitleAfterKey drops the "<key>: " a request's title often starts with,
// and a bundle's riders tag after it, since the row already shows the key;
// FT-12 never matches FT-121.
func TitleAfterKey(title, key string) string {
	rest, ok := strings.CutPrefix(title, key)
	if !ok || key == "" || rest == "" || (rest[0] != ':' && rest[0] != ' ') {
		return title
	}

	return cmp.Or(strings.TrimLeft(ref.TrimRiders(rest), ": -"), title)
}
