package day

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	dayfold "github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// Named is a task as text names it: its title first and its id after, the
// id alone when no title is known.
func Named(t *f10v1.TaskRef) string {
	if t.GetTitle() == "" {
		return t.GetId()
	}

	return t.GetTitle() + " (" + t.GetId() + ")"
}

// WindowText is a window in its own zone, such as "before 07:00
// Europe/Berlin". It is "" for none.
func WindowText(w *f10v1.DayWindow) string {
	if w.GetStart() == nil && w.GetEnd() == nil {
		return ""
	}

	loc := dayfold.Location(w.GetZone())
	clock := func(t time.Time) string { return t.In(loc).Format("15:04") }

	var text string

	switch {
	case w.GetStart() == nil:
		text = "before " + clock(w.GetEnd().AsTime())
	case w.GetEnd() == nil:
		text = "from " + clock(w.GetStart().AsTime())
	default:
		text = clock(w.GetStart().AsTime()) + "-" + clock(w.GetEnd().AsTime())
	}

	if w.GetZone() == "" {
		return text
	}

	return text + " " + w.GetZone()
}

// Render prints the Day: its tasks in order, then what was put off and
// what was left out.
func Render(w io.Writer, d *f10v1.Day) {
	fmt.Fprintf(w, "the Day · %s · %s\n", d.GetDate(), d.GetZone())

	if d.GetCheckError() != "" {
		fmt.Fprintf(w, "host  failed  %s\n", d.GetCheckError())
	}

	if len(d.GetTasks())+len(d.GetMoved())+len(d.GetLeftOut()) == 0 {
		fmt.Fprintln(w, "no Day saved for this date")

		return
	}

	reasons := map[string]string{}
	for _, g := range d.GetGroups() {
		reasons[g.GetName()] = g.GetReason()
	}

	for i, t := range d.GetTasks() {
		head := Named(t.GetTask())
		if n := t.GetPr().GetNumber(); n > 0 {
			head = strings.TrimSuffix(head, ")")
			if t.GetTask().GetTitle() == "" {
				head += " (PR #" + strconv.Itoa(int(n)) + ")"
			} else {
				head += ", PR #" + strconv.Itoa(int(n)) + ")"
			}
		}

		var marks []string

		switch t.GetState() {
		case f10v1.DayTaskState_DAY_TASK_STATE_FINISHED:
			marks = append(marks, "finished")
		case f10v1.DayTaskState_DAY_TASK_STATE_CLOSED:
			marks = append(marks, "closed unmerged")
		case f10v1.DayTaskState_DAY_TASK_STATE_PLANNED, f10v1.DayTaskState_DAY_TASK_STATE_UNSPECIFIED:
			if t.GetTask().GetId() == d.GetNext() {
				marks = append(marks, "next")
			}
		}

		if g := t.GetGroup(); g != "" {
			marks = append(marks, g)
		}

		fmt.Fprintf(w, "%2d. %s  [%s]\n", i+1, head, strings.Join(marks, " · "))

		detail := func(label, text string) {
			if text != "" {
				fmt.Fprintf(w, "    %s: %s\n", label, text)
			}
		}

		if c := t.GetCarried(); c != nil {
			detail("moved from "+c.GetFrom(), firstOf(c.GetReason(), "no reason given"))
			detail("then", strings.Join(nonEmpty(c.GetStage(), c.GetNext()), ", "))
		}

		if bar := BarText(t.GetProgress()); bar != "" {
			fmt.Fprintf(w, "    %s\n", bar)
		}

		detail("merged parts", partsText(t.GetProgress()))
		detail("window", WindowText(t.GetWindow()))
		detail("note", t.GetNote())

		var after []string
		for _, a := range t.GetAfter() {
			after = append(after, Named(a))
		}

		detail("after", strings.Join(after, ", "))
	}

	if len(d.GetMoved()) > 0 {
		fmt.Fprintln(w, "moved")

		for _, m := range d.GetMoved() {
			line := "    " + Named(m.GetTask()) + " to " + m.GetTo()
			if rest := nonEmpty(m.GetReason(), WindowText(m.GetWindow())); len(rest) > 0 {
				line += ": " + strings.Join(rest, ", ")
			}

			fmt.Fprintln(w, line)
		}
	}

	if len(d.GetLeftOut()) > 0 {
		fmt.Fprintln(w, "left out")

		for _, o := range d.GetLeftOut() {
			fmt.Fprintf(w, "    %s: %s\n", Named(o.GetTask()), firstOf(o.GetReason(), "no reason given"))
		}
	}

	for _, g := range d.GetGroups() {
		if g.GetReason() != "" {
			fmt.Fprintf(w, "%s: %s\n", g.GetName(), g.GetReason())
		}
	}
}

func nonEmpty(ss ...string) []string {
	var out []string

	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}

	return out
}

// The marks of a bar: a step passed or stood in, the step a blocked task
// stands in, and a step ahead.
const (
	markPassed  = "■"
	markBlocked = "▣"
	markAhead   = "□"
)

// BarText is a task's bar as one line: six marks, the step with its round
// and part, then whose move it is and what the move is, in words. A blocked
// bar says so and marks its step apart, so it reads with no colour. It is ""
// for a task with no progress.
func BarText(p *f10v1.Progress) string {
	at := slices.Index(lookaround.Steps, p.GetStep())
	if at < 0 {
		return ""
	}

	var marks strings.Builder

	for i := range lookaround.Steps {
		switch {
		case i == at && p.GetMover() == lookaround.MoverBlocked:
			marks.WriteString(markBlocked)
		case i <= at:
			marks.WriteString(markPassed)
		default:
			marks.WriteString(markAhead)
		}
	}

	step := strings.ToUpper(p.GetStep()[:1]) + p.GetStep()[1:]
	if p.GetGuessed() {
		step += "?"
	}

	parts := []string{step}

	if p.GetRound() > 1 {
		parts = append(parts, "review "+strconv.Itoa(int(p.GetRound())))
	}

	if p.GetPart() > 1 {
		parts = append(parts, "part "+strconv.Itoa(int(p.GetPart())))
	}

	out := "[" + marks.String() + "] " + strings.Join(parts, " · ")

	if mover := MoverText(p); mover != "" {
		out += " · " + mover
	}

	return out
}

// MoverText is whose move it is and what it is: "you: sanity check and
// merge", "agent: at review (5 of 9)", "blocked: waiting on FT-12". The
// reader's own move says you. It is "" where nothing is owed.
func MoverText(p *f10v1.Progress) string {
	var who string

	switch p.GetMover() {
	case lookaround.MoverPerson:
		who = firstOf(p.GetWho(), "person")
		if p.GetViewer() {
			who = "you"
		}
	case lookaround.MoverAgent:
		who = "agent"
	case lookaround.MoverBlocked:
		who = "blocked"
	default:
		return ""
	}

	if p.GetMove() == "" {
		return who
	}

	return who + ": " + p.GetMove()
}

func partsText(p *f10v1.Progress) string {
	var out []string

	for _, part := range p.GetParts() {
		out = append(out, "#"+strconv.Itoa(int(part.GetNumber())))
	}

	return strings.Join(out, ", ")
}
