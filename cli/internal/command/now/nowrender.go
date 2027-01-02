package now

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	dayfold "github.com/amberpixels/f10/cli/internal/day"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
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

// Render prints Now: how many tasks finished lately, the open ones in
// order, then what was put off, the candidates to add, and what stands still.
//
//nolint:gocognit,cyclop // one print, a block per part of the list
func Render(w io.Writer, n *f10v1.Now, now time.Time) {
	cal := n.GetCalendar()

	head := "Now"
	if cal != nil {
		head += " · " + dateText(cal.GetDate(), "Monday, 2 January") + " · " + cal.GetZone()
		if !cal.GetWorking() {
			head += " · not a working day"
		}
	}

	fmt.Fprintf(w, "%s · %s\n", head, lookaround.Plural(len(n.GetTasks()), "open task"))

	if n.GetCheckError() != "" {
		fmt.Fprintf(w, "host  failed  %s; a later `%s now` reads it again\n", n.GetCheckError(), edition.CLI())
	}

	if n.GetFinishedCount() > 0 {
		ids := make([]string, 0, len(n.GetFinished()))
		for _, t := range n.GetFinished() {
			ids = append(ids, t.GetTask().GetId())
		}

		when := "since " + n.GetFinishedSince().AsTime().In(now.Location()).Format("2006-01-02 15:04")
		if cal != nil {
			when = "today"
		}

		fmt.Fprintf(w, "finished %s (%d): %s\n", when, n.GetFinishedCount(), strings.Join(ids, ", "))
	}

	for i, t := range n.GetTasks() {
		renderTask(w, i+1, t, n.GetNext(), cal != nil)
	}

	if n.GetHandOrder() {
		fmt.Fprintln(w, "the order is yours: no fact moves a task until you give the order back on the page")
	}

	if line := TeammatesText(n.GetTeammates()); line != "" {
		fmt.Fprintln(w, line)
	}

	renderPool(w, n.GetCandidates(), n.GetCandidatesMore(), now)
	renderGroups(w, n.GetGroups())

	var still []string

	for _, t := range n.GetTasks() {
		if t.GetUntouched() {
			still = append(still, t.GetTask().GetId()+", since "+ago(now, t.GetMovedAt().AsTime()))
		}
	}

	if len(still) > 0 {
		fmt.Fprintf(w, "nothing happened for a week or more: %s\n", strings.Join(still, "; "))
	}

	if n.GetMany() {
		fmt.Fprintf(w, "%d tasks are open, and Now is meant for a few: put off what is not next\n", len(n.GetTasks()))
	}
}

// ago is how long before now t was, as f10 web says it: within 24 hours the
// time that passed, and the date after that.
func ago(now, t time.Time) string {
	switch since := now.Sub(t); {
	case since < time.Minute:
		return "just now"
	case since < time.Hour:
		return strconv.Itoa(int(since.Minutes())) + " min ago"
	case since < 24*time.Hour:
		return strconv.Itoa(int(since.Hours())) + " h ago"
	}

	t = t.In(now.Location())
	if t.Year() != now.Year() {
		return t.Format("2 Jan 2006")
	}

	return t.Format("2 Jan")
}

// dateText is a YYYY-MM-DD in layout. Text that is no date stays as it is.
func dateText(date, layout string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}

	return t.Format(layout)
}

const shortDate = "2 Jan"

// backText is when a task put off is back. The next working day is never
// given a date, because a holiday can move it.
func backText(on string, named bool) string {
	switch {
	case on == "":
		return ""
	case named:
		return "back on " + dateText(on, shortDate)
	default:
		return "back on the next working day"
	}
}

// RenderDay prints a Day saved before Now, as it stood.
func RenderDay(w io.Writer, d *f10v1.Day) {
	fmt.Fprintf(w, "the Day · %s · %s\n", d.GetDate(), d.GetZone())

	if len(d.GetTasks())+len(d.GetMoved())+len(d.GetLeftOut()) == 0 {
		fmt.Fprintln(w, "no Day saved for this date")

		return
	}

	var finished []string

	for _, t := range d.GetTasks() {
		if t.GetState() == f10v1.DayTaskState_DAY_TASK_STATE_FINISHED {
			finished = append(finished, t.GetTask().GetId())
		}
	}

	if len(finished) > 0 {
		fmt.Fprintf(w, "finished (%d): %s\n", len(finished), strings.Join(finished, ", "))
	}

	at := 0

	for _, t := range d.GetTasks() {
		if t.GetState() != f10v1.DayTaskState_DAY_TASK_STATE_FINISHED {
			at++
			renderTask(w, at, t, d.GetNext(), false)
		}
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
		fmt.Fprintln(w, "removed")

		for _, o := range d.GetLeftOut() {
			line := "    " + Named(o.GetTask())
			if o.GetReason() != "" {
				line += ": " + o.GetReason()
			}

			fmt.Fprintln(w, line)
		}
	}

	renderGroups(w, d.GetGroups())
}

// RenderFinished prints what landed, oldest first, in the zone asked for.
func RenderFinished(w io.Writer, res *f10v1.GetFinishedResponse) {
	when, layout := res.GetFrom(), "15:04"
	if res.GetTo() != res.GetFrom() {
		when, layout = when+" to "+res.GetTo(), "2006-01-02 15:04"
	}

	fmt.Fprintf(w, "finished · %s · %s\n", when, res.GetZone())

	if len(res.GetTasks()) == 0 {
		fmt.Fprintln(w, "    none")
	}

	loc := dayfold.Location(res.GetZone())

	for _, t := range res.GetTasks() {
		fmt.Fprintf(w, "    %s  %s\n", t.GetLandedAt().AsTime().In(loc).Format(layout), withPR(t.GetTask(), t.GetPr()))
	}
}

// withPR is a task as text names it, with its request's number.
func withPR(t *f10v1.TaskRef, pr *f10v1.PrRef) string {
	head := Named(t)

	switch n := pr.GetNumber(); {
	case n == 0:
		return head
	case t.GetTitle() == "":
		return head + " (PR #" + strconv.Itoa(int(n)) + ")"
	default:
		return strings.TrimSuffix(head, ")") + ", PR #" + strconv.Itoa(int(n)) + ")"
	}
}

func renderPool(w io.Writer, pool []*f10v1.DayCandidate, more int32, now time.Time) {
	if len(pool) == 0 {
		return
	}

	fmt.Fprintln(w, "candidates")

	for _, c := range pool {
		fmt.Fprintln(w, CandidateLine(c, now))
	}

	if more > 0 {
		fmt.Fprintf(w, "    and %d more\n", more)
	}
}

func renderGroups(w io.Writer, groups []*f10v1.DayGroup) {
	for _, g := range groups {
		if g.GetReason() != "" {
			fmt.Fprintf(w, "%s: %s\n", g.GetName(), g.GetReason())
		}
	}
}

// renderTask prints one open task, at its place in the list. today says the
// list is a working day's and not a saved Day.
//
//nolint:gocognit,cyclop // one mark or one line per fact of the task
func renderTask(w io.Writer, at int, t *f10v1.DayTask, next string, today bool) {
	var marks []string

	if t.GetState() == f10v1.DayTaskState_DAY_TASK_STATE_CLOSED {
		marks = append(marks, "closed unmerged")
	} else if t.GetTask().GetId() == next {
		marks = append(marks, "next")
	}

	switch {
	case t.GetMustSince() != "":
		marks = append(marks, "had to be done on "+dateText(t.GetMustSince(), shortDate))
	case t.GetMust() && today:
		marks = append(marks, "must be done today")
	case t.GetMust():
		marks = append(marks, "must be done that day")
	}

	if t.GetAlone() {
		marks = append(marks, "deploys alone")
	}

	if g := t.GetGroup(); g != "" {
		marks = append(marks, g)
	}

	if size := t.GetSize(); size != "" {
		marks = append(marks, size)
	}

	fmt.Fprintf(w, "%2d. %s  [%s]\n", at, withPR(t.GetTask(), t.GetPr()), strings.Join(marks, " · "))

	detail := func(label, text string) {
		if text != "" {
			fmt.Fprintf(w, "    %s: %s\n", label, text)
		}
	}

	if t.GetLeftOverSince() != "" {
		fmt.Fprintf(w, "    left over since %s\n", dateText(t.GetLeftOverSince(), shortDate))
	}

	if c := t.GetCarried(); c != nil && today {
		detail("put off on "+dateText(c.GetFrom(), shortDate), firstOf(c.GetReason(), "no reason given"))
		detail("then", strings.Join(nonEmpty(c.GetStage(), c.GetNext()), ", "))
	} else if c != nil {
		detail("moved from "+c.GetFrom(), firstOf(c.GetReason(), "no reason given"))
		detail("then", strings.Join(nonEmpty(c.GetStage(), c.GetNext()), ", "))
	}

	if bar := BarText(t.GetProgress()); bar != "" {
		fmt.Fprintf(w, "    %s\n", bar)
	}

	detail("merged parts", partsText(t.GetProgress()))

	// a bundle opens to its members, each with its own step and sign-off
	if members := t.GetMembers(); len(members) > 1 {
		detail("bundle", MembersSummary(members))

		for _, m := range members {
			line := "      " + Named(m.GetTask())
			if rest := nonEmpty(m.GetProgress().GetStep(), SignOffText(m.GetSignOff())); len(rest) > 0 {
				line += "  " + strings.Join(rest, ", ")
			}

			fmt.Fprintln(w, line)
		}
	}

	if t.GetWindowMissed() {
		end := t.GetWindow().GetEnd().AsTime().In(dayfold.Location(t.GetWindow().GetZone()))
		detail("missed its window", WindowText(t.GetWindow())+" on "+end.Format(shortDate))
	} else {
		detail("window", WindowText(t.GetWindow()))
	}

	// a note about a fact that no longer holds is not printed as true
	if !t.GetNoteOutdated() {
		detail("note", t.GetNote())
	}

	var after []string
	for _, a := range t.GetAfter() {
		after = append(after, Named(a))
	}

	detail("after", strings.Join(after, ", "))
}

// TeammatesText says which proposed tasks are not in Now because they are
// somebody else's, "" with none.
func TeammatesText(left []*f10v1.DayTeammate) string {
	if len(left) == 0 {
		return ""
	}

	names := make([]string, len(left))
	for i, t := range left {
		names[i] = Named(t.GetTask()) + ", " + t.GetWho()
	}

	return "left out, planned earlier but a teammate's: " + strings.Join(names, "; ")
}

// SignOffText is a member's sign-off in a few words, "" for a task nobody
// has to accept.
func SignOffText(s *f10v1.SignOff) string {
	switch {
	case s.GetWho() == "":
		return ""
	case s.GetGiven():
		return "accepted by " + s.GetWho()
	default:
		return "waits for " + s.GetWho()
	}
}

// MembersSummary counts a bundle's tasks and where their sign-offs stand,
// such as "11 tasks: 9 accepted, 2 waiting". A bundle nobody has to accept
// anything of is its count alone.
func MembersSummary(members []*f10v1.BundleMember) string {
	accepted, waiting := 0, 0

	for _, m := range members {
		switch s := m.GetSignOff(); {
		case s.GetWho() == "":
		case s.GetGiven():
			accepted++
		default:
			waiting++
		}
	}

	out := lookaround.Plural(len(members), "task")

	var parts []string
	if accepted > 0 {
		parts = append(parts, strconv.Itoa(accepted)+" accepted")
	}

	if waiting > 0 {
		parts = append(parts, strconv.Itoa(waiting)+" waiting")
	}

	if len(parts) > 0 {
		out += ": " + strings.Join(parts, ", ")
	}

	return out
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

// BarText is a task's bar as one line of words. It holds six marks and the
// step with its round and part, then whose move it is. A blocked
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

	step := firstOf(p.GetWord(), lookaround.WordOver(p.GetStep()))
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

// MoverText is whose move it is and what it is, such as "agent: reviewing
// (6 of 9)" or "blocked: waiting on FT-12". The reader's own move says you.
// It is "" where nothing is owed.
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
	case lookaround.MoverDrive:
		who = edition.CLI() // the word a person knows the daemon by
	case lookaround.MoverBlocked:
		who = "blocked"
	default:
		return ""
	}

	if p.GetMove() == "" {
		return who
	}

	step := drivestore.Doing{Text: p.GetMove(), Look: p.GetLook()}
	if p.GetSince() != nil {
		step.Since = p.GetSince().AsTime()
	}

	if p.GetSlowAt() != nil {
		step.SlowAt = p.GetSlowAt().AsTime()
	}

	return who + ": " + step.SlowLine(time.Now())
}

func partsText(p *f10v1.Progress) string {
	var out []string

	for _, part := range p.GetParts() {
		out = append(out, "#"+strconv.Itoa(int(part.GetNumber())))
	}

	return strings.Join(out, ", ")
}

// CandidateLine is one candidate as a line: its name, its bar, and why it
// is in the pool. One the person put off or sent back says so, with their
// reason.
func CandidateLine(c *f10v1.DayCandidate, now time.Time) string {
	line := "    " + Named(c.GetTask())

	switch bar := BarText(c.GetProgress()); {
	case c.GetPutOff():
		return line + ": " + strings.Join(nonEmpty(
			"put off "+ago(now, c.GetPutOffAt().AsTime()), backText(c.GetBackOn(), c.GetDayNamed()), c.GetReason(),
		), ", ")
	case c.GetRemoved():
		return line + ": " + strings.Join(nonEmpty("sent back by you", c.GetReason()), ", ")
	case bar != "":
		line += "  " + bar
	}

	why := strings.Join(nonEmpty(c.GetWhy().GetText(), c.GetPriority(), c.GetSize()), ", ")
	if why != "" {
		line += "  (" + why + ")"
	}

	return line
}

// RenderCandidates prints the pool: its tasks in order, the
// count of the ones not listed, and with hidden the ones the person hid.
func RenderCandidates(w io.Writer, res *f10v1.GetCandidatesResponse, hidden bool, now time.Time) {
	fmt.Fprintln(w, "candidates")

	for _, n := range res.GetNotes() {
		fmt.Fprintf(w, "note  %s\n", n)
	}

	if len(res.GetCandidates()) == 0 {
		fmt.Fprintln(w, "    none")
	}

	for _, c := range res.GetCandidates() {
		line := CandidateLine(c, now)
		if c.GetHidden() {
			line += "  [not a candidate]"
		}

		fmt.Fprintln(w, line)
	}

	if more := res.GetMore(); more > 0 {
		fmt.Fprintf(w, "    and %d more\n", more)
	}

	switch {
	case hidden && len(res.GetHidden()) > 0:
		fmt.Fprintln(w, "not candidates")

		for _, c := range res.GetHidden() {
			fmt.Fprintln(w, CandidateLine(c, now))
		}
	case len(res.GetHidden()) > 0:
		fmt.Fprintf(w, "%d hidden: --hidden lists them\n", len(res.GetHidden()))
	}
}
