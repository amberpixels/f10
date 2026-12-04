package regression

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/lore"
)

// A Landing is a commit that names a task the way a landing does.
type Landing struct {
	SHA, Short, Subject string
}

// LandingQuery is what names the tasks: a subject that opens with one of
// IDs (upper-cased, in Prefix's format), a Task: or Change: trailer naming
// one, or one of Lines as a whole line of the message, such as a closing
// line or a merge's own subject.
type LandingQuery struct {
	Prefix string
	IDs    map[string]bool
	Lines  []string
}

// TaskLandings is every commit in rev that names one of the query's tasks,
// newest first: the one proof that a task landed, which finish and start
// share. The branch tip being in rev proves nothing, since a branch with no
// commits of its own is there too. git's --grep only narrows the log; each
// commit is matched here, so a body line opening with an id names nothing.
func TaskLandings(ctx context.Context, dir, rev string, q LandingQuery) []Landing {
	args := []string{"log", "-E", "-i", "--format=%H%x1f%h%x1f%s%x1f" +
		"%(trailers:key=" + lore.TrailerTask + ",valueonly,separator=%x20)%x1f" +
		"%(trailers:key=" + lore.TrailerChange + ",valueonly,separator=%x20)%x1f%B%x1e"}

	for _, id := range slices.Sorted(maps.Keys(q.IDs)) {
		quoted := regexp.QuoteMeta(id)
		args = append(args, "--grep=^"+quoted+"([^0-9]|$)", "--grep=^"+lore.TrailerTask+": "+quoted+"$",
			"--grep=^"+lore.TrailerChange+": "+quoted+`(\.[0-9]+)?$`)
	}

	for _, l := range q.Lines {
		if l != "" {
			args = append(args, "--grep=^"+regexp.QuoteMeta(l)+"$")
		}
	}

	if len(args) == 3 {
		return nil
	}

	log := gitx.Out(ctx, dir, append(args, rev, "--")...)

	var out []Landing

	for rec := range strings.SplitSeq(log, "\x1e") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x1f", 6)
		if len(f) < 6 || !q.names(f[2], f[3], f[4], f[5]) {
			continue
		}

		out = append(out, Landing{SHA: f[0], Short: f[1], Subject: f[2]})
	}

	return out
}

func (q LandingQuery) names(subject, tasks, changes, body string) bool {
	if q.IDs[strings.ToUpper(SubjectTask(q.Prefix, subject))] {
		return true
	}

	// every Task: id counts, so a bundle's rider landed too
	for id := range strings.FieldsSeq(tasks) {
		if q.IDs[strings.ToUpper(id)] {
			return true
		}
	}

	for change := range strings.FieldsSeq(changes) {
		if q.IDs[strings.ToUpper(ChangeTask(change))] {
			return true
		}
	}

	for line := range strings.SplitSeq(body, "\n") {
		if l := strings.TrimSpace(line); l != "" && slices.Contains(q.Lines, l) {
			return true
		}
	}

	return false
}
