package standup

import (
	"slices"
	"time"

	"github.com/amberpixels/f10/cli/internal/calendar"
)

// How a report's start was chosen, echoed as its period.
const (
	PeriodLastStandup    = "last_standup"
	PeriodLastWorkingDay = "last_working_day"
	PeriodSince          = "since"
	PeriodWeek           = "week"
)

// Last is the standup the user last reported: when, and the start it used.
type Last struct {
	At    time.Time `json:"at"`
	Since time.Time `json:"since"`
}

// Resolve picks the period's start. A standup reported earlier today gives
// its own start again, so a second report the same day is not empty; with
// nothing stored it returns PeriodLastWorkingDay and a zero time, for the
// caller to settle with calendar.LastActiveWorkday once it has the activity.
func Resolve(now, since time.Time, week bool, last *Last) (time.Time, string) {
	switch {
	case !since.IsZero():
		return since, PeriodSince
	case week:
		return calendar.LastWeekStart(now), PeriodWeek
	case last == nil:
		return time.Time{}, PeriodLastWorkingDay
	case sameDay(last.At.In(now.Location()), now):
		return last.Since, PeriodLastStandup
	default:
		return last.At, PeriodLastStandup
	}
}

// ActivityTimes is every time the user did something in the report's period.
func ActivityTimes(r Report) []time.Time {
	return activityTimes(r.Tasks, r.Other, r.Reviewed, r.Since)
}

func activityTimes(tasks []Task, other Other, reviewed []ReviewedPR, since time.Time) []time.Time {
	var out []time.Time

	for _, t := range tasks {
		out = append(out, taskTimes(t, since)...)
	}

	out = append(out, taskTimes(Task{PRs: other.PRs, Commits: other.Commits}, since)...)

	for _, p := range reviewed {
		out = append(out, actionTimes(p, since)...)
	}

	return out
}

// A Day is a local date a task had activity on, with that day's class alone:
// work on Monday and a base merge on Tuesday is work on one, upkeep on the
// other.
type Day struct {
	Date  string `json:"date"`
	Class string `json:"class"`
}

// SetDays fills in the local dates with activity, report-wide and per task
// and reviewed PR, from the same times, so a task's day is always one of the
// report's. It runs after Merge, so a merged task gets every repository's days.
func SetDays(s *Standup, loc *time.Location) {
	s.Days = []string{}

	for i := range s.Projects {
		p := &s.Projects[i]
		// days that start at midnight are the dates of a project with no calendar
		week := calendar.Week{}
		if p.Week != nil {
			week = *p.Week
		}

		s.Days = append(s.Days, Days(activityTimes(p.Tasks, p.Other, p.Reviewed, s.Since), week, loc)...)

		for j := range p.Tasks {
			setTaskDays(&p.Tasks[j], s.Since, week, loc)
		}

		for j := range p.Reviewed {
			p.Reviewed[j].Days = Days(actionTimes(p.Reviewed[j], s.Since), week, loc)
		}
	}

	slices.Sort(s.Days)
	s.Days = slices.Compact(s.Days)
}

func setTaskDays(t *Task, since time.Time, week calendar.Week, loc *time.Location) {
	t.Days = []Day{}

	for _, d := range Days(taskTimes(*t, since), week, loc) {
		on := week.At(since.In(loc))
		from := on.StartOf(d)
		to := week.At(from).End
		if from.Before(since) {
			from = since
		}

		t.Days = append(t.Days, Day{Date: d, Class: taskClass(*t, from, to)})
	}
}

func taskTimes(t Task, since time.Time) []time.Time {
	var out []time.Time

	add := func(at time.Time) {
		if inWindow(at, since, time.Time{}) {
			out = append(out, at)
		}
	}

	for _, p := range t.PRs {
		add(p.CreatedAt)

		if p.MergedAt != nil {
			add(*p.MergedAt)
		}

		for _, c := range p.Commits {
			add(c.At)
		}

		for _, fp := range p.ForcePushes {
			add(fp.At)
		}
	}

	for _, c := range t.Commits {
		add(c.At)
	}

	for _, a := range t.Activity {
		add(a.At)
	}

	return out
}

func actionTimes(p ReviewedPR, since time.Time) []time.Time {
	var out []time.Time

	for _, a := range p.Actions {
		if inWindow(a.At, since, time.Time{}) {
			out = append(out, a.At)
		}
	}

	return out
}

// inWindow reports at within [from, to); a zero to has no end.
func inWindow(at, from, to time.Time) bool {
	return !at.IsZero() && !at.Before(from) && (to.IsZero() || at.Before(to))
}

// Days is the dates of week's days the times belong to in loc, ascending,
// each once.
func Days(times []time.Time, week calendar.Week, loc *time.Location) []string {
	out := []string{}
	for _, t := range times {
		out = append(out, week.At(t.In(loc)).Date)
	}

	slices.Sort(out)

	return slices.Compact(out)
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()

	return ay == by && am == bm && ad == bd
}
