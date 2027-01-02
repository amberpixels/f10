package taskfiles

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/seriesend"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// The words other code asks a kind by.
const (
	Plan     = "plan"
	Spike    = "spike"
	Verdict  = "verdict"
	Findings = "findings"
	Handoff  = "handoff"
	Demo     = "demo"
)

// spikeSuffix ends the key of a spike's report among the archived plans.
const spikeSuffix = ".spike"

// All is every kind of file f10 keeps for a task. Each call gives a fresh
// registry, so a caller may add to its own.
func All() Registry {
	return Registry{
		{
			Word: "brief", Dir: "debug", Name: "Debug brief", Earlier: "Earlier debug brief", Read: readBrief,
			Find: func(in *Folders, task string) []*File {
				return liveThenArchived(in, "Debug brief", task, in.DebugBrief(task), storage.ArchiveOf(in.Debug()))
			},
		},
		{
			Word: Plan, Dir: "plans", Name: "Plan", Earlier: "Earlier plan",
			Find: func(in *Folders, task string) []*File {
				return liveThenArchived(in, "Plan", task, in.Plan(task), in.Archive())
			},
		},
		{
			Word: Spike, Dir: "spikes", Name: "Spike report", Earlier: "Earlier spike report",
			Find: func(in *Folders, task string) []*File {
				// finish keeps the report beside the plans, as <id>.spike.md
				return append([]*File{{Name: task, Title: "Spike report", Path: in.Spike(task)}},
					archived(in, "Spike report", in.Archive(), task+spikeSuffix)...)
			},
		},
		{
			Word: Verdict, Dir: "verdicts", Name: "Verdict", Stays: true, Titled: true,
			Find: findVerdicts, Read: readVerdict,
		},
		{Word: Findings, Dir: "reviews", Name: "Review round", Find: findRounds, Read: readFindings},
		{
			Word: Handoff, Dir: "handoffs", Name: "Handoff", Earlier: "Earlier handoff",
			Find: func(in *Folders, task string) []*File {
				return liveThenArchived(
					in, "Handoff", task, archive.TaskHandoff(in.Root, task), storage.ArchiveOf(in.Handoffs()),
				)
			},
		},
		{Word: Demo, Dir: "demo", Name: "Demo report", AllCurrent: true, Stays: true, OnePage: true, Find: findDemo},
	}
}

func liveThenArchived(in *Folders, title, task, live, dir string) []*File {
	var out []*File
	if in.has(live) {
		out = append(out, &File{Name: task, Title: title, Path: live})
	}

	return append(out, archived(in, title, dir, task)...)
}

// archived is the files an archive dir keeps under id. The first one
// archived has the live file's own name, so each is named apart from it.
func archived(in *Folders, title, dir, id string) []*File {
	var out []*File

	for _, p := range archivedPaths(in, dir, id) {
		out = append(out, &File{
			Name: storage.ArchiveDir + "/" + base(p), Title: title + " (archived)", Path: p, Archived: true,
		})
	}

	return out
}

// archivedPaths is `<id>.md` and every `<id>.<n>.md` in an archive dir, the
// one written last first, since a re-plan takes the lowest free name. The n
// must be a number, so FT-1 never lists FT-1.5's files for a tracker whose
// ids carry a dot.
func archivedPaths(in *Folders, dir, id string) []string {
	var paths []string

	for name := range in.In(dir) {
		rest, mine := strings.CutPrefix(name, id)
		rest, text := strings.CutSuffix(rest, ".md")

		if !mine || !text {
			continue
		}

		if n, err := strconv.Atoi(strings.TrimPrefix(rest, ".")); rest == "" || rest[0] == '.' && err == nil && n > 0 {
			paths = append(paths, filepath.Join(dir, name))
		}
	}

	slices.Sort(paths)
	slices.SortStableFunc(paths, func(a, b string) int { return archive.ModTime(b).Compare(archive.ModTime(a)) })

	return paths
}

func readBrief(text, _ string) Facts {
	b, ok := ready.ParseBrief(text)

	switch {
	case !ok:
		return Facts{}
	case b.NotABug():
		return Facts{Note: "Not a bug"}
	case b.Confidence == "":
		return Facts{}
	}

	out := Facts{Note: "Cause " + b.Confidence}
	if b.Confidence == "confirmed" {
		out.Tone = Good
	}

	return out
}

func findVerdicts(in *Folders, task string) []*File {
	var out []*File

	for _, p := range in.numbered(in.Verdicts(task)) {
		out = append(out, &File{Name: base(p), Title: "Verdict " + base(p), Path: p})
	}

	return out
}

func readVerdict(text, path string) Facts {
	// read apart from the parse, so a file that does not parse keeps its subject
	out := Facts{Subject: headerValue(text, "subject")}

	if v, ok := archive.ParseVerdict(text, path); ok {
		out.Verdict, out.Note = &v, capital(v.Outcome.Verdict)

		switch v.Outcome.Verdict {
		case "proceed":
			out.Tone = Good
		case "stop":
			out.Tone = Bad
		case "":
		default:
			out.Tone = Careful
		}
	}

	return out
}

// findRounds is the open series' rounds, then each archived series', the
// newest series and the last round of each first.
func findRounds(in *Folders, task string) []*File {
	var out []*File

	add := func(dir, series, prefix string) {
		for _, p := range in.numbered(dir) {
			name := "Review round " + base(p)
			out = append(out, &File{
				Name: prefix + base(p), Title: name, Label: name, Path: p, Series: series, Archived: series != "",
			})
		}
	}

	add(in.Reviews(task), "", "")

	dir := storage.ArchiveOf(in.Reviews(""))

	var numbers []int

	for name, e := range in.In(dir) {
		if n, ok := seriesend.Number(name, task); ok && e.IsDir() {
			numbers = append(numbers, n)
		}
	}

	slices.Sort(numbers)
	slices.Reverse(numbers)

	for _, n := range numbers {
		series := task + "." + strconv.Itoa(n)
		add(filepath.Join(dir, series), series, series+"/")
	}

	return out
}

func readFindings(text, _ string) Facts {
	f, err := findings.Parse(text)
	if err != nil {
		return Facts{}
	}

	t := f.Tally()
	if t.Found == 0 {
		return Facts{Note: "Clean", Tone: Good, Findings: f}
	}

	out := Facts{Note: fmt.Sprintf("%d found, %d fixed", t.Found, t.Fixed), Tone: Good, Findings: f}
	if t.Open > 0 {
		out.Tone = Careful
	}

	return out
}

// findDemo is the demo's local page, then the published one. All else in
// its folder is what they show, so it is supporting.
func findDemo(in *Folders, task string) []*File {
	var out, rest []*File

	dir := in.Demo(task)
	if !in.has(dir) {
		return nil
	}

	page, url := filepath.Join(dir, storage.DemoHTML), in.DemoPublished(task)
	published := "Demo report, published"

	if fsx.Exists(page) {
		out = append(out, &File{Name: storage.DemoHTML, Title: "Demo report", Path: page})
		published = "Published demo"
	}

	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == page {
			return nil //nolint:nilerr // an unreadable entry is left out, not an error
		}

		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil //nolint:nilerr // outside the dir: left out
		}

		f := &File{Name: filepath.ToSlash(rel), Title: filepath.ToSlash(rel), Path: p, Supporting: true}
		if f.Name == storage.DemoURL {
			f.Title = "Demo report (published url)"

			// a file with no address in it opens nothing
			if url != "" {
				f.Label, f.URL, f.Supporting = published, url, false
				out = append(out, f)

				return nil
			}
		}

		rest = append(rest, f)

		return nil
	})

	return append(out, rest...)
}

func base(p string) string { return strings.TrimSuffix(filepath.Base(p), ".md") }

func capital(s string) string {
	if s == "" {
		return ""
	}

	return strings.ToUpper(s[:1]) + s[1:]
}

// headerValue is a `key: value` line from the header a file opens with, ""
// when the header has none.
func headerValue(text, key string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			return ""
		}

		if v, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.TrimSpace(v)
		}
	}

	return ""
}
