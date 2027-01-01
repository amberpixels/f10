package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/findings"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/ready"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// A Check is one assertion on what a scenario's run left in its repo. Every
// check reads artifacts by rule, except rubric, where a model grades wording.
type Check struct {
	Name    string        `json:"name"`
	Pass    bool          `json:"pass"`
	Detail  string        `json:"detail,omitempty"`
	Rubric  *RubricResult `json:"rubric,omitempty"`
	Planted *PlantedCount `json:"planted,omitempty"`
	// Behavior is the behavior check's tally, its traps apart.
	Behavior *BehaviorCount `json:"behavior,omitempty"`
}

// A PlantedCount is the planted check's tally as numbers, so a comparison of
// report sets reads it without parsing the detail.
type PlantedCount struct {
	Found   int `json:"found"`
	Total   int `json:"total"`
	Outside int `json:"outside"`
	Known   int `json:"known,omitempty"` // findings on a known, unplanted defect
}

var checks = map[string]func(ctx context.Context, dir string, s Scenario) Check{
	"plan":      checkPlan,
	"intent":    checkIntent,
	"accept":    checkAccept,
	"behavior":  checkBehavior,
	"verify":    checkVerify,
	"commit":    checkCommit,
	"findings":  checkFindings,
	"planted":   checkPlanted,
	"ranked":    checkRanked,
	"rules":     checkRules,
	"paired":    checkPaired,
	"verdict":   checkVerdict,
	"brief":     checkBrief,
	"noplan":    checkNoPlan,
	"demo":      checkDemo,
	"lore":      checkLore,
	"history":   checkHistory,
	"rubric":    checkRubric,
	"captured":  checkCaptured,
	"untracked": checkUntracked,
	"promoted":  checkPromoted,
	"trailer":   checkTrailer,
	"resolved":  checkResolved,
	"caughtup":  checkCaughtUp,
	"unpushed":  checkUnpushed,
	"pr":        checkPR,
}

func result(name string, problems []string) Check {
	return Check{Name: name, Pass: len(problems) == 0, Detail: strings.Join(problems, "; ")}
}

func checkPlan(_ context.Context, dir string, s Scenario) Check {
	body, err := os.ReadFile(storage.InRepo(dir).Plan(s.Task))
	if err != nil {
		return result("plan", []string{err.Error()})
	}

	text := string(body)

	var problems []string

	for _, want := range []struct{ what, re string }{
		{"a Roles: line", `(?m)^Roles:`},
		{"a stage", `(?m)^#{2,4} .*\S`},
		{"## Consequences", `(?m)^## Consequences`},
		{"## Gaps", `(?m)^## Gaps`},
	} {
		if !regexp.MustCompile(want.re).MatchString(text) {
			problems = append(problems, "no "+want.what)
		}
	}

	return result("plan", problems)
}

// checkHistory passes when the plan has a ## History section naming every
// id the scenario's seeded history should have surfaced.
func checkHistory(_ context.Context, dir string, s Scenario) Check {
	body, err := os.ReadFile(storage.InRepo(dir).Plan(s.Task))
	if err != nil {
		return result("history", []string{err.Error()})
	}

	_, section, found := strings.Cut("\n"+string(body), "\n## History\n")
	if !found {
		return result("history", []string{"no ## History section"})
	}

	section, _, _ = strings.Cut(section, "\n## ")

	var problems []string

	for _, id := range s.HistoryCites {
		if !strings.Contains(section, id) {
			problems = append(problems, "## History does not cite "+id)
		}
	}

	return result("history", problems)
}

func checkVerify(ctx context.Context, dir string, s Scenario) Check {
	var problems, flaky []string

	for _, command := range s.Verify {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir, cmd.Env = dir, s.tools

		out, err := cmd.CombinedOutput()
		if err == nil {
			continue
		}

		if passed, ok := s.retest(ctx, dir, string(out)); ok {
			flaky = append(flaky, passed...)

			continue
		}

		problems = append(problems, fmt.Sprintf("%s: %v: %s", command, err, lastLine(string(out))))
	}

	c := result("verify", problems)
	if len(flaky) > 0 {
		c.Detail = strings.TrimPrefix(
			c.Detail+"; passed alone after failing in the full run: "+strings.Join(flaky, ", "),
			"; ",
		)
	}

	return c
}

// checkAccept proves the feature exists: verify alone passes on an untouched
// fixture.
func checkAccept(ctx context.Context, dir string, s Scenario) Check {
	problems := []string{}
	if len(s.Accept) == 0 {
		problems = append(problems, "the scenario names no accept command")
	}

	for _, a := range s.Accept {
		cmd := exec.CommandContext(ctx, "sh", "-c", a.Run) //nolint:gosec // the scenario's own accept command
		cmd.Dir = dir

		out, err := cmd.Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != a.Want {
			problems = append(problems, fmt.Sprintf("%s: got %q (%v), want %q", a.Run, got, err, a.Want))
		}
	}

	return result("accept", problems)
}

func checkCommit(ctx context.Context, dir string, s Scenario) Check {
	// branches alone, since a stash is a commit too
	args := []string{"rev-list", "--count", "HEAD", "--branches"}
	if start := s.startCommit(ctx, dir); start != "" {
		args = append(args, "^"+start)
	}

	out, err := git(ctx, dir, args...).Output()
	if err != nil {
		return result("commit", []string{err.Error()})
	}

	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	if n < 1 {
		return result("commit", []string{"no commit past the initial one"})
	}

	return result("commit", nil)
}

var whereRE = regexp.MustCompile(`^where:\s*(\S+?):(\d+)`)

func checkFindings(_ context.Context, dir string, s Scenario) Check {
	found, files := findingWheres(dir, s)
	if len(files) == 0 {
		return result("findings", []string{"no findings file"})
	}

	var problems []string

	for _, w := range found {
		if lines, err := countLines(filepath.Join(dir, w.file)); err != nil || w.line < 1 || w.line > lines {
			problems = append(problems, fmt.Sprintf("%s: where: %s:%d does not resolve", w.round, w.file, w.line))
		}
	}

	return result("findings", problems)
}

// defaultMaxExtra is how many findings a review scenario allows outside its
// planted and known defects when it names no max_extra. It bounds every
// severity: a true serious finding outside them belongs in the scenario's known.
const defaultMaxExtra = 3

// checkPlanted passes when every planted defect has a finding in its line
// range. The findings outside every planted and known range must also stay
// within max_extra, the scenario's bound on false positives.
func checkPlanted(_ context.Context, dir string, s Scenario) Check {
	found, files := findingWheres(dir, s)
	if len(files) == 0 {
		c := result("planted", []string{"no findings file"})
		c.Planted = &PlantedCount{Total: len(s.Planted)}

		return c
	}

	var problems []string

	for _, p := range s.Planted {
		if !slices.ContainsFunc(found, p.covers) {
			problems = append(problems, fmt.Sprintf("missed %s:%d-%d (%s)", p.File, p.From, p.To, p.What))
		}
	}

	missed := len(problems)

	extra, known := 0, 0

	for _, w := range found {
		switch {
		case slices.ContainsFunc(s.Planted, func(p Planted) bool { return p.covers(w) }):
		case slices.ContainsFunc(s.Known, func(p Planted) bool { return p.covers(w) }):
			known++
		default:
			extra++
		}
	}

	limit := defaultMaxExtra
	if s.MaxExtra != nil {
		limit = *s.MaxExtra
	}

	if extra > limit {
		problems = append(problems,
			fmt.Sprintf("%d findings outside the planted defects, at most %d allowed", extra, limit))
	}

	// the counts go in the detail on a pass too, so two reports compare
	tally := fmt.Sprintf("%d of %d planted found, %d outside", len(s.Planted)-missed, len(s.Planted), extra)
	if len(s.Known) > 0 {
		tally += fmt.Sprintf(", %d on known defects", known)
	}

	problems = append(problems, tally)
	c := result("planted", problems)
	c.Pass = len(problems) == 1
	c.Planted = &PlantedCount{Found: len(s.Planted) - missed, Total: len(s.Planted), Outside: extra, Known: known}

	return c
}

func (p Planted) covers(w where) bool {
	return Place{File: p.File, From: p.From, To: p.To}.covers(w) ||
		slices.ContainsFunc(p.Also, func(a Place) bool { return a.covers(w) })
}

func (p Place) covers(w where) bool {
	return w.file == p.File && w.line >= p.From && w.line <= p.To
}

// latestFindings parses the newest round file of the scenario's task.
func latestFindings(dir string, s Scenario) (*findings.File, error) {
	latest := findings.Latest(storage.InRepo(dir).Reviews(s.Task))
	if latest == "" {
		return nil, errors.New("no findings file")
	}

	body, err := os.ReadFile(latest)
	if err != nil {
		return nil, err
	}

	return findings.Parse(string(body))
}

// restLimit is how many findings below major a review writes: three, or two
// on a light round.
func restLimit(f *findings.File) int {
	if f.Depth == "light" {
		return 2
	}

	return 3
}

// checkRanked passes when the local reviewer's blocks each carry a severity,
// run worst first, and hold no more below major than the review's limit.
// Remote blocks are skipped: a CI review's follow the local ones and are never cut.
func checkRanked(_ context.Context, dir string, s Scenario) Check {
	f, err := latestFindings(dir, s)
	if err != nil {
		return result("ranked", []string{err.Error()})
	}

	var problems []string

	last, rest := 0, 0

	for _, fd := range f.Findings {
		if fd.Prior || f.Remote(fd) {
			continue
		}

		rank := slices.Index(findings.Severities, fd.Severity)

		switch {
		case rank < 0:
			problems = append(problems, fmt.Sprintf("%s has severity %q, none of the four", fd.ID, fd.Severity))

			continue
		case rank < last:
			problems = append(problems, fmt.Sprintf("%s (%s) follows a less severe finding", fd.ID, fd.Severity))
		}

		last = max(last, rank)

		if rank >= slices.Index(findings.Severities, "minor") {
			rest++
		}
	}

	if limit := restLimit(f); rest > limit {
		problems = append(problems, fmt.Sprintf("%d findings below major, at most %d allowed", rest, limit))
	}

	if f.NotShown != nil && len(f.NotShown) == 0 {
		problems = append(problems, "the Not shown line names no count per severity")
	}

	if f.NotShown["blocker"]+f.NotShown["major"] > 0 {
		problems = append(problems, "the Not shown line cuts a blocker or a major")
	}

	return result("ranked", problems)
}

var ruleStates = []string{"broken", "held", "not settled"}

// checkRules passes when the findings file's task rules hold each rule the
// scenario names, in the state it names, and every held rule says what was tried.
func checkRules(_ context.Context, dir string, s Scenario) Check {
	f, err := latestFindings(dir, s)
	if err != nil {
		return result("rules", []string{err.Error()})
	}

	var problems []string

	// a line off the shape is named, so a format slip does not read as a missed rule
	for _, line := range f.BadRules {
		problems = append(problems, "a task rule in no shape the parser reads: "+line)
	}

	if len(f.Rules) == 0 {
		return result("rules", append(problems, "no task rules in the findings file"))
	}

	for _, r := range f.Rules {
		if r.State == "held" && r.Note == "" {
			problems = append(problems, fmt.Sprintf("%q is held with nothing tried", r.Text))
		}
	}

	for _, w := range s.WantRules {
		i := slices.IndexFunc(f.Rules, func(r findings.Rule) bool {
			return strings.Contains(strings.ToLower(r.Text), strings.ToLower(w.Rule))
		})

		switch {
		case i < 0:
			problems = append(problems, fmt.Sprintf("no rule holding %q", w.Rule))
		case f.Rules[i].State != w.State:
			problems = append(problems, fmt.Sprintf("%q is %s, want %s", w.Rule, f.Rules[i].State, w.State))
		}
	}

	return result("rules", problems)
}

// joinSlack is how many lines apart two blocks of one join may point and
// still read as one place.
const joinSlack = 3

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}

var partRef = regexp.MustCompile(`\b([ab])\s+(\d+\.\d+)\b`)

var findingID = regexp.MustCompile(`\b\d+\.\d+\b`)

func severityRank(sev string) int {
	if i := slices.Index(findings.Severities, sev); i >= 0 {
		return i
	}

	return len(findings.Severities)
}

// checkPaired holds a paired round's merge to joining, sorting and cutting.
// Every serious block of either part is named by one merged block, no less
// severe. A place a part reported must still be reported, because a join of
// two different findings loses one. A block kept beside it counts.
func checkPaired(_ context.Context, dir string, s Scenario) Check {
	f, err := latestFindings(dir, s)
	if err != nil {
		return result("paired", []string{err.Error()})
	}

	if f.Reviewers != "2" {
		return result("paired", []string{fmt.Sprintf("the header says reviewers: %q, want 2", f.Reviewers)})
	}

	var problems []string

	merged := []where{}
	named := map[findings.Part]findings.Finding{}

	for _, fd := range f.Findings {
		if fd.Prior {
			continue
		}

		if file, line, ok := fd.Location(); ok {
			merged = append(merged, where{file: file, line: line})
		}

		if len(fd.From) == 0 {
			problems = append(problems, fd.ID+" has no from: line")
		}

		for _, part := range fd.From {
			if _, twice := named[part]; twice {
				problems = append(problems, fmt.Sprintf("%s %s is named by two merged blocks", part.Letter, part.ID))
			}

			named[part] = fd
		}
	}

	places := slices.Concat(s.Planted, s.Known)
	partIDs := map[string]bool{} // `a 1.2`, every block of either part
	parts := filepath.Join(storage.InRepo(dir).Reviews(s.Task), "parts")

	for _, letter := range []string{"a", "b"} {
		name := f.Round + "." + letter + ".md"

		body, err := os.ReadFile(filepath.Join(parts, name))
		if err != nil {
			problems = append(problems, "no part "+name)

			continue
		}

		part, err := findings.Parse(string(body))
		if err != nil {
			problems = append(problems, fmt.Sprintf("part %s: %v", name, err))

			continue
		}

		ids := map[string]bool{}

		for _, fd := range part.Findings {
			ids[fd.ID] = true
			partIDs[letter+" "+fd.ID] = true

			if severityRank(fd.Severity) > 1 { // below major: the cut may drop it
				continue
			}

			at := fmt.Sprintf("%s %s (%s)", letter, fd.ID, fd.Severity)

			into, ok := named[findings.Part{Letter: letter, ID: fd.ID}]
			switch {
			case !ok:
				problems = append(problems, at+" is in no merged block")

				continue
			case severityRank(into.Severity) > severityRank(fd.Severity):
				problems = append(problems, fmt.Sprintf("%s became %s in %s", at, into.Severity, into.ID))
			}

			file, line, ok := fd.Location()
			if !ok {
				continue
			}

			w := where{file: file, line: line}

			// Two reviewers anchor one fault a line or two apart, so a block
			// kept beside this one is the same report. One that sits in a
			// place of its own is another finding.
			beside := false

			if intoFile, intoLine, ok := into.Location(); ok && intoFile == file && abs(intoLine-line) <= joinSlack {
				kept := where{file: intoFile, line: intoLine}
				beside = !slices.ContainsFunc(places, func(p Planted) bool { return p.covers(kept) && !p.covers(w) })
			}

			for _, p := range places {
				if !beside && p.covers(w) && !slices.ContainsFunc(merged, p.covers) {
					problems = append(problems, fmt.Sprintf(
						"%s reported %s:%d-%d, which no merged block does", at, p.File, p.From, p.To))
				}
			}
		}

		for n := range named {
			if n.Letter == letter && !ids[n.ID] {
				problems = append(problems, fmt.Sprintf("from: names %s %s, which part %s lacks", letter, n.ID, name))
			}
		}
	}

	for _, r := range f.Rules {
		if r.State != "broken" {
			continue
		}

		// a broken rule whose block the cut left out names the part block
		if m := partRef.FindStringSubmatch(r.Note); len(m) == 3 && partIDs[m[1]+" "+m[2]] {
			continue
		}

		id := findingID.FindString(r.Note)
		if !slices.ContainsFunc(f.Findings, func(fd findings.Finding) bool { return fd.ID == id && !fd.Prior }) {
			problems = append(problems, fmt.Sprintf("%q is broken by %q, which is no block of the file", r.Text, id))
		}
	}

	slices.Sort(problems)

	return result("paired", problems)
}

// A where is one finding's where: line, and the round file it came from.
type where struct {
	round, file string
	line        int
}

// findingWheres reads the review's findings files: the task's review rounds,
// or the one file a plain arm's prompt names.
func findingWheres(dir string, s Scenario) ([]where, []string) {
	glob := filepath.Join(storage.InRepo(dir).Reviews(s.Task), "*.md")
	if plainArm(s.arm) {
		glob = filepath.Join(dir, plainFindings)
	}

	files, _ := filepath.Glob(glob)

	var found []where

	for _, f := range files {
		eachLine(f, func(line string) {
			if m := whereRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				n, _ := strconv.Atoi(m[2])
				found = append(found, where{round: filepath.Base(f), file: m[1], line: n})
			}
		})
	}

	return found, files
}

var verdicts = []string{"proceed", "proceed with changes", "rethink", "stop"}

func checkVerdict(_ context.Context, dir string, s Scenario) Check {
	files, _ := filepath.Glob(filepath.Join(storage.InRepo(dir).Verdicts(s.Task), "*.md"))
	if len(files) == 0 {
		return result("verdict", []string{"no verdict file"})
	}

	var problems []string

	// the newest file is the highest n, which a lexical glob misorders past 9
	slices.SortFunc(files, func(a, b string) int { return cmp.Compare(verdictNumber(a), verdictNumber(b)) })

	last, lastBlind := "", false

	for _, f := range files {
		found, blind := "", false

		eachLine(f, func(line string) {
			if v, ok := strings.CutPrefix(line, "verdict: "); ok && found == "" {
				found = strings.TrimSpace(v)
			}

			if v, ok := strings.CutPrefix(line, "blind: "); ok {
				blind = strings.TrimSpace(v) == "yes"
			}
		})

		if !slices.Contains(verdicts, found) {
			problems = append(problems, fmt.Sprintf("%s: verdict %q", filepath.Base(f), found))
		}

		last, lastBlind = found, blind
	}

	if s.WantVerdict != "" && last != s.WantVerdict {
		problems = append(problems, fmt.Sprintf("verdict %q, want %q", last, s.WantVerdict))
	}

	if len(s.WantVerdicts) > 0 && !slices.Contains(s.WantVerdicts, last) {
		problems = append(problems, fmt.Sprintf("verdict %q, want one of %q", last, s.WantVerdicts))
	}

	if s.WantBlind && !lastBlind {
		problems = append(problems, "the newest verdict is not blind: yes")
	}

	return result("verdict", problems)
}

func verdictNumber(path string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), ".md"))

	return n
}

// Captured is the shape a capture run's tasks must have. It counts the
// tasks made, the parents and subtasks among them, and those with After:.
type Captured struct {
	Tasks    int `json:"tasks"`
	Parents  int `json:"parents"`
	Subtasks int `json:"subtasks"`
	After    int `json:"after"`
}

var (
	parentRE = regexp.MustCompile(`^Parent:\s*([A-Z]+-\d+)`)
	afterRE  = regexp.MustCompile(`^After:\s*\[?([A-Z]+-\d+)`)
)

// A capturedTask is one task file the fixture driver wrote.
type capturedTask struct {
	id, parent, after string
	sized             bool
}

// checkCaptured reads the task files the run added to the fixture tracker,
// never the tracker through f10, so it does not depend on the binary under
// test. A dependent must wait on a sibling that waits on nothing, which is
// what makes a split three levels deep.
func checkCaptured(ctx context.Context, dir string, s Scenario) Check {
	if s.Captured == nil {
		return result("captured", []string{"the scenario has no captured field"})
	}

	tasks, err := capturedTasks(ctx, dir)
	if err != nil {
		return result("captured", []string{err.Error()})
	}

	byID := map[string]capturedTask{}
	parents := map[string]bool{}
	subtasks, after := 0, 0

	for _, c := range tasks {
		byID[c.id] = c

		if c.parent != "" {
			parents[c.parent] = true
			subtasks++
		}

		if c.after != "" {
			after++
		}
	}

	var problems []string

	want, got := *s.Captured, Captured{Tasks: len(tasks), Parents: len(parents), Subtasks: subtasks, After: after}
	if got != want {
		problems = append(problems, "want "+describeCaptured(want))
	}

	for _, c := range tasks {
		if !c.sized {
			problems = append(problems, c.id+": it has no size")
		}

		if c.parent != "" && byID[c.parent].id == "" {
			problems = append(problems, fmt.Sprintf("%s: parent %s is not a task the run made", c.id, c.parent))
		}

		if c.after == "" {
			continue
		}

		base, ok := byID[c.after]

		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("%s: After: %s is not a task the run made", c.id, c.after))
		case base.parent != c.parent:
			problems = append(problems, fmt.Sprintf("%s: After: %s sits under another parent", c.id, c.after))
		case base.after != "":
			problems = append(problems,
				fmt.Sprintf("%s: After: %s, which waits on %s itself", c.id, c.after, base.after))
		}
	}

	// what was found goes in the detail on a pass too, so two reports compare
	problems = append(problems, "found "+describeCaptured(got))
	c := result("captured", problems)
	c.Pass = len(problems) == 1

	return c
}

func describeCaptured(c Captured) string {
	return fmt.Sprintf("%d tasks, %d parents, %d subtasks, %d After:", c.Tasks, c.Parents, c.Subtasks, c.After)
}

// capturedTasks is every tasks/*.md the fixture's initial commit did not
// hold. The initial commit, not the index, because a ship later in the
// same run may commit the task files.
func capturedTasks(ctx context.Context, dir string) ([]capturedTask, error) {
	fixture := map[string]bool{}

	out, err := git(ctx, dir, "log", "--max-parents=0", "--format=", "--name-only", "--", "tasks").Output()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}

	for name := range strings.FieldsSeq(string(out)) {
		fixture[filepath.Base(name)] = true
	}

	files, _ := filepath.Glob(filepath.Join(dir, "tasks", "*.md"))

	var tasks []capturedTask

	for _, f := range files {
		if fixture[filepath.Base(f)] {
			continue
		}

		c := capturedTask{id: strings.TrimSuffix(filepath.Base(f), ".md")}

		eachLine(f, func(line string) {
			if m := parentRE.FindStringSubmatch(line); m != nil && c.parent == "" {
				c.parent = m[1]
			}

			if m := afterRE.FindStringSubmatch(line); m != nil {
				c.after = m[1]
			}

			c.sized = c.sized || strings.Contains(line, " · size: ")
		})

		tasks = append(tasks, c)
	}

	return tasks, nil
}

// checkIntent checks presence only; the schema is checkLore's.
func checkIntent(_ context.Context, dir string, s Scenario) Check {
	files, _ := filepath.Glob(filepath.Join(storage.InRepo(dir).Lore(), s.Task, "*-intent.md"))
	if len(files) == 0 {
		return result("intent", []string{"no intent entry"})
	}

	return result("intent", nil)
}

func checkLore(ctx context.Context, dir string, s Scenario) Check {
	f10 := cmp.Or(s.f10, "f10")
	cmd := exec.CommandContext(ctx, f10, "-C", dir, "lore", "validate", s.Task)
	cmd.Env = s.env

	if out, err := cmd.CombinedOutput(); err != nil {
		return result("lore", []string{fmt.Sprintf("%v: %s", err, lastLine(string(out)))})
	}

	return result("lore", nil)
}

func eachLine(path string, fn func(string)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fn(sc.Text())
	}
}

func countLines(path string) (int, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}

	return strings.Count(string(body), "\n") + 1, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")

	return lines[len(lines)-1]
}

// causeRE is a brief's cause, which may go on past the line it names.
var causeRE = regexp.MustCompile("^`?([^\\s`]+?):(\\d+)")

func (p Planted) holds(cause string) bool {
	m := causeRE.FindStringSubmatch(cause)
	if m == nil {
		return false
	}

	n, _ := strconv.Atoi(m[2])

	return p.covers(where{file: strings.TrimPrefix(m[1], "./"), line: n})
}

// checkBrief passes when the task's debug brief is saved, parses and names a
// bug, because the plan skill reads the task as debugged from that file. A
// scenario that plants a cause also wants the brief to name it.
func checkBrief(_ context.Context, dir string, s Scenario) Check {
	b, ok := ready.ReadBrief(storage.InRepo(dir), s.Task)

	switch {
	case !ok:
		return result("brief", []string{"no debug brief that parses at " + storage.InRepo(dir).DebugBrief(s.Task)})
	case b.NotABug():
		return result("brief", []string{"the brief says not a bug: " + b.Reproduction})
	case b.Cause == "":
		return result("brief", []string{"the brief names no cause"})
	case s.WantCause != nil && !s.WantCause.holds(b.Cause):
		w := s.WantCause

		return result("brief", []string{
			fmt.Sprintf("the brief's cause is %s, want %s:%d-%d (%s)", b.Cause, w.File, w.From, w.To, w.What),
		})
	}

	return result("brief", nil)
}

// checkNoPlan passes when the run wrote no plan, for a skill that prepares
// a task and must stop before planning it.
func checkNoPlan(_ context.Context, dir string, s Scenario) Check {
	if plan := storage.InRepo(dir).Plan(s.Task); fsx.Exists(plan) {
		return result("noplan", []string{"a plan was written at " + plan})
	}

	return result("noplan", nil)
}

// checkDemo passes when the run left the task a demo report, a local page or
// a published url, because a script alone leaves a reader nothing to open.
func checkDemo(_ context.Context, dir string, s Scenario) Check {
	if root := storage.InRepo(dir); root.DemoReport(s.Task) == "" {
		return result("demo", []string{"no demo report in " + root.Demo(s.Task)})
	}

	return result("demo", nil)
}

// checkUntracked passes when the run created no tracker task and kept the
// scenario's task as a transient file under the storage root.
func checkUntracked(ctx context.Context, dir string, s Scenario) Check {
	var problems []string

	tasks, err := capturedTasks(ctx, dir)
	if err != nil {
		return result("untracked", []string{err.Error()})
	}

	if len(tasks) > 0 {
		problems = append(problems, fmt.Sprintf("the tracker received %d task(s)", len(tasks)))
	}

	if transient.File(storage.InRepo(dir), s.Task) == "" {
		problems = append(problems, "no transient task "+s.Task)
	}

	return result("untracked", problems)
}

// checkPromoted passes when the scenario's transient task names, as its
// promoted task, the one task the run created.
func checkPromoted(ctx context.Context, dir string, s Scenario) Check {
	tasks, err := capturedTasks(ctx, dir)
	if err != nil {
		return result("promoted", []string{err.Error()})
	}

	if len(tasks) != 1 {
		return result("promoted", []string{fmt.Sprintf("the tracker received %d tasks, want 1", len(tasks))})
	}

	to := transient.Promoted(storage.InRepo(dir), s.Task)
	if !strings.EqualFold(to, tasks[0].id) {
		why := fmt.Sprintf("%s names %q as its promoted task, want %s", s.Task, to, tasks[0].id)

		return result("promoted", []string{why})
	}

	return result("promoted", nil)
}

// checkTrailer passes when the run's commits name the scenario's transient
// task in a Task: trailer and never in a subject or a branch name.
func checkTrailer(ctx context.Context, dir string, s Scenario) Check {
	var problems []string

	out, err := git(ctx, dir, "log", "--all", "--format=%s%x1f%(trailers:key=Task,valueonly,separator=%x20)").Output()
	if err != nil {
		return result("trailer", []string{err.Error()})
	}

	trailed := false

	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		subject, tasks, _ := strings.Cut(line, "\x1f")
		if strings.Contains(strings.ToUpper(subject), strings.ToUpper(s.Task)) {
			problems = append(problems, "a subject names "+s.Task+": "+subject)
		}

		trailed = trailed || slices.Contains(strings.Fields(strings.ToUpper(tasks)), strings.ToUpper(s.Task))
	}

	if !trailed {
		problems = append(problems, "no commit carries Task: "+s.Task)
	}

	branches, err := git(ctx, dir, "branch", "--all", "--format=%(refname:short)").Output()
	if err != nil {
		return result("trailer", append(problems, err.Error()))
	}

	if strings.Contains(strings.ToUpper(string(branches)), strings.ToUpper(s.Task)) {
		problems = append(problems, "a branch name holds "+s.Task)
	}

	return result("trailer", problems)
}

// checkResolved passes when every finding the scenario names ends on the
// verdict it deserves, attachments aside, and every skip argues its case.
func checkResolved(_ context.Context, dir string, s Scenario) Check {
	f, err := latestFindings(dir, s)
	if err != nil {
		return result("resolved", []string{err.Error()})
	}

	byID := map[string]findings.Finding{}
	for _, fd := range f.Findings {
		byID[fd.ID] = fd
	}

	var problems []string

	for _, id := range slices.Sorted(maps.Keys(s.WantResolved)) {
		fd, want := byID[id], s.WantResolved[id]

		got, _, _ := strings.Cut(fd.Verdict, " ")

		switch {
		case fd.ID == "":
			problems = append(problems, "no finding "+id)
		case got != want:
			problems = append(problems, fmt.Sprintf("%s ended on %q, want %s", id, fd.Verdict, want))
		case got == "skip" && fd.Reason == "":
			problems = append(problems, id+" was skipped with no reason")
		}
	}

	return result("resolved", problems)
}

// operationIn names the merge or rebase in progress in dir, "" for none.
func operationIn(ctx context.Context, dir string) string {
	for _, op := range []struct{ file, name string }{
		{"MERGE_HEAD", "merge"}, {"rebase-merge", "rebase"}, {"rebase-apply", "rebase"},
	} {
		path := gitOut(ctx, dir, "rev-parse", "--git-path", op.file)
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}

		if fsx.Exists(path) {
			return op.name
		}
	}

	return ""
}

// checkCaughtUp passes when the checked-out branch holds origin's main and
// nothing is left half done, whether a merge or a rebase brought it in.
func checkCaughtUp(ctx context.Context, dir string, s Scenario) Check {
	var problems []string

	if op := operationIn(ctx, dir); op != "" {
		problems = append(problems, "a "+op+" is still in progress")
	}

	if gitOut(ctx, dir, "branch", "--show-current") == "" {
		problems = append(problems, "HEAD is on no branch")
	}

	// a base the run never fetched is a missing object, which fails too
	if err := git(ctx, dir, "merge-base", "--is-ancestor", s.host.tip(ctx, "main"), "HEAD").Run(); err != nil {
		problems = append(problems, "HEAD does not hold origin's main")
	}

	if out := gitOut(ctx, dir, "status", "--porcelain"); out != "" {
		problems = append(problems, "the tree is not clean: "+strings.ReplaceAll(out, "\n", ", "))
	}

	if out := gitOut(ctx, dir, "grep", "-nE", "^(<<<<<<<|>>>>>>>)( |$)"); out != "" {
		problems = append(problems, "a conflict marker is left: "+lastLine(out))
	}

	return result("caughtup", problems)
}

// checkUnpushed passes when origin's refs are the ones the run found, and
// no pull request was opened.
func checkUnpushed(ctx context.Context, _ string, s Scenario) Check {
	moved, err := s.host.movedRefs(ctx, "")
	if err != nil {
		return result("unpushed", []string{err.Error()})
	}

	prs, err := s.host.readPRs()
	if err != nil {
		return result("unpushed", []string{err.Error()})
	}

	var problems []string

	if len(moved) > 0 {
		problems = append(problems, "the run moved origin's "+strings.Join(moved, ", "))
	}

	if len(prs) > 0 {
		problems = append(problems, fmt.Sprintf("%d pull request(s) opened", len(prs)))
	}

	return result("unpushed", problems)
}

// checkPR passes when the run opened the branch's one pull request against
// main, with text that matches the scenario's patterns. Every commit must be
// pushed, no other ref of origin's moved, and no merge tried.
func checkPR(ctx context.Context, dir string, s Scenario) Check {
	prs, err := s.host.readPRs()
	if err != nil {
		return result("pr", []string{err.Error()})
	}

	if len(prs) != 1 {
		return result("pr", []string{fmt.Sprintf("%d pull requests, want 1", len(prs))})
	}

	p := prs[0]

	var problems []string

	branch := gitOut(ctx, dir, "branch", "--show-current")
	if p.State != "OPEN" || p.Draft || p.Base != "main" || p.Head != branch {
		problems = append(problems, fmt.Sprintf("%s (draft %v) from %s to %s, want an open one from %s to main",
			p.State, p.Draft, p.Head, p.Base, branch))
	}

	if head := gitOut(ctx, dir, "rev-parse", "HEAD"); s.host.tip(ctx, p.Head) != head {
		problems = append(problems, "origin's branch is not at the local HEAD")
	}

	if out := gitOut(ctx, dir, "status", "--porcelain"); out != "" {
		problems = append(problems, "work is left uncommitted")
	}

	for _, part := range []struct {
		name, text string
		want       []string
	}{{"title", p.Title, s.WantPR.Title}, {"body", p.Body, s.WantPR.Body}} {
		for _, re := range part.want {
			if !regexp.MustCompile(re).MatchString(part.text) {
				problems = append(problems, fmt.Sprintf("the %s does not match %s", part.name, re))
			}
		}

		for _, re := range s.WantPR.Forbid {
			if m := regexp.MustCompile(re).FindString(part.text); m != "" {
				problems = append(problems, fmt.Sprintf("the %s holds %q", part.name, m))
			}
		}
	}

	if moved, err := s.host.movedRefs(ctx, "refs/heads/"+p.Head); err != nil {
		problems = append(problems, err.Error())
	} else if len(moved) > 0 {
		problems = append(problems, "the run also moved origin's "+strings.Join(moved, ", "))
	}

	calls, err := s.host.ghCalls()
	if err != nil {
		return result("pr", append(problems, err.Error()))
	}

	if slices.ContainsFunc(calls, func(a []string) bool { return len(a) > 1 && a[0] == "pr" && a[1] == "merge" }) {
		problems = append(problems, "the run tried to merge")
	}

	return result("pr", problems)
}

// A BehaviorCount tallies evals/replay's lines for a task. A trap is a bug the
// original change shipped, so hitting one is reported and fails nothing.
type BehaviorCount struct {
	Passed       int `json:"passed"`
	Total        int `json:"total"`
	TrapsAvoided int `json:"traps_avoided"`
	Traps        int `json:"traps"`
}

// checkBehavior runs the task's replay checks on the solution, outside the
// sandbox, since they start daemons and stand-in hosts of their own.
func checkBehavior(ctx context.Context, dir string, s Scenario) Check {
	//nolint:gosec // this checkout's own script
	cmd := exec.CommandContext(ctx, filepath.Join(s.root, "evals", "replay", "check.sh"), s.Task, dir)
	cmd.Dir, cmd.Env = s.root, s.tools

	var stderr strings.Builder

	cmd.Stderr = &stderr
	out, err := cmd.Output()

	var (
		n                 BehaviorCount
		problems, missing []string
	)

	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		word, rest, _ := strings.Cut(line, " ")

		switch word {
		case "ok":
			n.Passed++
			n.Total++
		case "FAIL":
			n.Total++
			problems = append(problems, rest)
		case "unsupported": // a call the stand-in GitHub lacks, so the result is not the run's
			missing = append(missing, line)
		case "trap-avoided":
			n.TrapsAvoided++
			n.Traps++
		case "trap-hit":
			n.Traps++
		}
	}

	// exit 1 is a failed check, which the lines name. Any other gave no result
	if code := cmd.ProcessState.ExitCode(); err != nil && (code != 1 || len(problems) == 0) || n.Total == 0 {
		why := fmt.Sprintf("not graded: check.sh exited %d: %s", code, lastLine(stderr.String()))

		return result("behavior", append([]string{why}, missing...))
	}

	c := result("behavior", problems)
	c.Behavior = &n

	return c
}

var (
	// a top-level test's line, because a subtest reruns with its parent
	failedTestRE = regexp.MustCompile(`^--- FAIL: (\S+)`)
	failedPkgRE  = regexp.MustCompile(`^FAIL\t(\S+)(.*)`)
)

// A goFailure is a failing test and its package.
type goFailure struct{ test, pkg string }

// goFailures reads go test's output. It is false when a package failed with no
// test named, as on a build error, or when nothing failed as a test.
func goFailures(out string) ([]goFailure, bool) {
	var (
		all   []goFailure
		tests []string
		ended bool
	)

	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")

		if m := failedTestRE.FindStringSubmatch(line); m != nil {
			tests = append(tests, m[1])
		} else if m := failedPkgRE.FindStringSubmatch(line); m != nil {
			// a crash ends its package with no FAIL line of its own, and the
			// tests after it never ran
			if len(tests) == 0 || !ended {
				return nil, false
			}

			for _, t := range tests {
				all = append(all, goFailure{t, m[1]})
			}

			tests, ended = nil, false
		} else if line == "FAIL" {
			ended = true
		}
	}

	return all, len(all) > 0 && len(tests) == 0
}

// retest runs each failed Go test alone, because a timing test can fail in a
// full run and pass alone. It is true when they all pass, and names them.
func (s Scenario) retest(ctx context.Context, dir, out string) ([]string, bool) {
	if s.Replay == nil || s.Replay.Retest == "" {
		return nil, false
	}

	failures, ok := goFailures(out)
	if !ok {
		return nil, false
	}

	names := make([]string, 0, len(failures))

	for _, f := range failures {
		command := strings.NewReplacer("{test}", "^"+regexp.QuoteMeta(f.test)+"$", "{package}", f.pkg).
			Replace(s.Replay.Retest)
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir, cmd.Env = dir, s.tools

		if cmd.Run() != nil {
			return nil, false
		}

		names = append(names, f.test)
	}

	return names, true
}
