package facts

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/dashboard"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// The frontmatter declares every typed fact, and the default fills the rest.

// A Fact is one typed value and where it came from.
type Fact struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Origin Origin `json:"origin"`
}

// A Problem is something wrong with the declaration. An error stops the
// commands that act on facts; a warning is shown and nothing else.
type Problem struct {
	Error   bool   `json:"error,omitempty"`
	Message string `json:"message"`
	// File is the user's file the problem is in, "" for the project's facts
	File string `json:"-"`
	// Project is the project.md the problem is in, its path, or the bare name
	// when the layers were merged before it showed. "" is none.
	Project string `json:"-"`
	// Edition says the edition's plugin is at fault, not any project.md
	Edition bool `json:"-"`
}

// projectFile is the file a project declares itself in.
const projectFile = "project.md"

// A source is a fact as the frontmatter declares it.
type source struct {
	set    bool
	shown  string // the value as config prints it
	origin Origin
}

// settle records the frontmatter's fact, else the default, and reports
// whether the frontmatter declared it.
func (e *Effective) settle(key string, fm source, def Fact) bool {
	if fm.set {
		e.Facts = append(e.Facts, Fact{Key: key, Value: fm.shown, Origin: fm.origin})

		return true
	}

	if def.Value != "" {
		e.Facts = append(e.Facts, def)
	}

	return false
}

// scalar records a one-word setting's fact, the frontmatter's value else its
// default, and returns the value in force.
func (e *Effective) scalar(fm *layered, key string) string {
	k := wordNamed(key)

	if value := *k.field(&fm.Declared); value != "" {
		e.Facts = append(e.Facts, Fact{Key: key, Value: value, Origin: fm.originOf(key)})

		return value
	}

	if k.Default != "" {
		e.Facts = append(e.Facts, Fact{Key: key, Value: k.Default, Origin: OriginOf(OriginDefault)})
	}

	return k.Default
}

func (e *Effective) problem(isError bool, format string, args ...any) {
	e.Problems = append(
		e.Problems,
		Problem{Error: isError, Project: projectFile, Message: fmt.Sprintf(format, args...)},
	)
}

// ErrorProblems are the problems that stop a command.
func (e *Effective) ErrorProblems() []Problem {
	var out []Problem

	for _, p := range e.Problems {
		if p.Error {
			out = append(out, p)
		}
	}

	return out
}

// Errors are ErrorProblems' messages, one per line.
func (e *Effective) Errors() string {
	var msgs []string
	for _, p := range e.ErrorProblems() {
		msgs = append(msgs, p.Message)
	}

	return strings.Join(msgs, "\n")
}

// resolve settles every typed fact from the merged frontmatter, the layout
// and the probes; declared tells whether a Review section is written.
func (e *Effective) resolve(fm *layered, declared map[string]section, lay *layout.Layout, pb *probe.Probes) {
	fmSource := func(key, shown string) source {
		if _, ok := fm.origin[key]; !ok || shown == "" {
			return source{}
		}

		return source{set: true, shown: shown, origin: DeclaredFrontmatter(fm.origin[key])}
	}

	e.Visibility = e.scalar(fm, "visibility")

	// out-of-tree declares itself by location, so finding it there is
	// detection, not the schema's default
	storageDefault := Fact{Key: "storage", Value: wordNamed("storage").Default, Origin: OriginOf(OriginDefault)}
	if outOfTree(lay) {
		storageDefault = Fact{Key: "storage", Value: "out-of-tree", Origin: OriginOf(OriginDetected)}
		e.Storage = "out-of-tree"
	}

	if e.settle("storage", fmSource("storage", fm.Storage), storageDefault) {
		e.Storage = fm.Storage
	}

	// layering is layout's to read, since it decides which files load
	if lay.LayeringDeclared {
		e.Facts = append(e.Facts, Fact{Key: "layering", Value: lay.Layering, Origin: DeclaredFrontmatter("worktree")})
	}

	e.resolveTracker(fm, fmSource, lay, pb)
	e.resolveHosting(fm)
	e.Edition = e.scalar(fm, "edition")

	e.ReportBack = e.scalar(fm, "report_back") != "off"
	e.Reports = e.scalar(fm, "reports")
	e.Watch = e.scalar(fm, "watch")
	e.WatchCatchup = e.scalar(fm, "watch_catchup") == "on"
	e.WatchCI = e.scalar(fm, "watch_ci") == "on"
	e.WebFinish = e.scalar(fm, "web_finish") == "on"
	e.Debug = e.scalar(fm, "debug") == "on"
	e.DebugCostly = e.scalar(fm, "debug_costly")
	e.PaneCommands = e.scalar(fm, "panes.commands")
	e.PaneDemoScript = e.scalar(fm, "panes.demo_script")

	if e.UpkeepPaths = fm.Standup.Upkeep; e.UpkeepPaths != nil {
		e.Facts = append(e.Facts, Fact{
			Key:    "standup.upkeep",
			Value:  strings.Join(e.UpkeepPaths, ", "),
			Origin: DeclaredFrontmatter(fm.origin["standup"]),
		})
	}

	// frontmatter only: the prose heading stays the commands of a project
	// that scopes none, and the rules of one that does
	if e.Verify = fm.Verify; e.Verify != nil {
		e.VerifyOrigin = DeclaredIn(fm.origin["verify"])
		e.Facts = append(e.Facts, Fact{
			Key:    "verify",
			Value:  verifyShown(e.Verify),
			Origin: DeclaredFrontmatter(fm.origin["verify"]),
		})
	}

	_, reviewDeclared := declared["Review"]
	e.resolveReview(fm, fmSource, reviewDeclared, pb)

	// after review: a CI review in a flow asks whether a remote reviewer is
	// declared
	e.resolveFlows(fm)
	e.resolveAgents(fm)
	e.resolvePaces(fm, pb.LocalOnly())
	e.resolveDashboard(fm)
	e.resolveCandidates(fm)
	e.resolveServices(fm)
	e.resolveCalendar(fm)

	if e.WebFinish && !e.FinishCapped() {
		e.problem(false, "web_finish: on changes nothing here: it lets a person's Finish in %s web "+
			"merge under `ceiling: { finish: off }`, which this project does not declare", edition.CLI())
	}
}

// resolveCandidates records the candidates key, one fact per subkey a layer
// declared. A status list left out beside them shows its tracker's default,
// because it still applies.
func (e *Effective) resolveCandidates(fm *layered) {
	c := fm.Candidates
	e.Candidates = Candidates{Backlog: c.Backlog, Deeper: c.Deeper, Limit: c.Limit}

	if c.empty() {
		return
	}

	backlog, deeper := e.candidateDefaults()

	for _, f := range []struct {
		key      string
		declared Labels
		def      string
	}{
		{"candidates.backlog", c.Backlog, backlog},
		{"candidates.deeper", c.Deeper, deeper},
	} {
		fact := Fact{
			Key: f.key, Value: strings.Join(f.declared, ", "), Origin: DeclaredFrontmatter(fm.origin["candidates"]),
		}

		switch {
		case f.declared == nil:
			fact.Value, fact.Origin = f.def, OriginOf(OriginDefault)
		case len(f.declared) == 0:
			fact.Value = "off (an empty list)"
		}

		e.Facts = append(e.Facts, fact)
	}

	if limit := limitShown(c.Limit); limit != "" {
		e.Facts = append(e.Facts, Fact{
			Key: "candidates.limit", Value: limit, Origin: DeclaredFrontmatter(fm.origin["candidates"]),
		})
	}
}

// candidateDefaults says what the backlog and the deeper list read when the
// project does not name them. The config reads no task, so a default that
// turns on what the tasks carry names both cases.
func (e *Effective) candidateDefaults() (string, string) {
	const mine, nobodys = "the open tasks assigned to you", "the open tasks assigned to nobody"

	switch e.TrackerKind {
	case TrackerGitHub:
		return "the issue statuses in the planned category, less any named for deeper; with no issue statuses, " + mine,
			"the issue statuses in the backlog category, less any named for backlog; with no issue statuses, " + nobodys
	case TrackerGitLab, TrackerFiles:
		return mine, nobodys
	default:
		backlog, deeper := e.Candidates.Filled(DefaultBacklog, DefaultDeeper)

		return strings.Join(backlog, ", ") + "; where tasks are only open or closed, " + mine,
			strings.Join(deeper, ", ") + "; where tasks are only open or closed, " + nobodys
	}
}

func limitShown(n int) string {
	if n <= 0 {
		return ""
	}

	return strconv.Itoa(n)
}

// resolveDashboard records the merged web key, one fact per key a
// layer set. Its values and files are read by the dashboard package when
// f10 web is served, so a wrong one never fails this load.
func (e *Effective) resolveDashboard(fm *layered) {
	e.Dashboard = fm.Dashboard
	e.Dashboard.Theme.Logo = e.scalar(fm, "web.theme.logo")

	fact := func(key, value string) {
		e.Facts = append(e.Facts, Fact{Key: key, Value: value, Origin: fm.originOf(key)})
	}

	for _, part := range []struct {
		name string
		m    map[string]string
	}{
		{"colors", fm.Dashboard.Theme.Colors},
		{"dark", fm.Dashboard.Theme.Dark},
		{"fonts", fm.Dashboard.Theme.Fonts},
	} {
		for _, k := range slices.Sorted(maps.Keys(part.m)) {
			fact("web.theme."+part.name+"."+k, part.m[k])
		}
	}

	for _, name := range slices.Sorted(maps.Keys(fm.Dashboard.Pages)) {
		page := fm.Dashboard.Pages[name]
		if page.Blocks != nil {
			fact("web.pages."+name+".blocks", strings.Join(page.Blocks, ", "))
		}

		if page.Template != "" {
			fact("web.pages."+name+".template", page.Template)
		}
	}
}

// DashboardDirs are the web directories, the winning layer's first:
// one inside each instructions directory the project declares, so a file
// follows the layers the frontmatter does.
func DashboardDirs(lay *layout.Layout) []string {
	var dirs []string

	for _, layer := range slices.Backward(lay.ProjectLayers()) {
		dirs = append(dirs, filepath.Join(layer.Dir, dashboard.Dir))
	}

	return dirs
}

func (e *Effective) resolveTracker(
	fm *layered,
	fmSource func(key, shown string) source,
	lay *layout.Layout,
	pb *probe.Probes,
) {
	fmKind := TrackerKind(fm.Tracker.Kind)
	if !slices.Contains(TrackerKinds, fmKind) {
		fmKind = "" // check() reports it
	}

	// a checkout with no host CLI to reach issues keeps its tasks as files:
	// no remote, or one on a local path. A driver kept without a declared
	// kind still answers, as it did before files existed.
	var localDefault Fact
	if pb != nil && pb.CLI.Value == "none" && !driverKept(lay) {
		localDefault = Fact{Key: "tracker.kind", Value: TrackerFiles.String(), Origin: OriginOf(OriginDetected)}
	}

	switch {
	case e.settle("tracker.kind", fmSource("tracker", fmKind.String()), localDefault):
		e.TrackerKind = fmKind
	case localDefault.Value != "":
		e.TrackerKind = TrackerFiles
	default:
		e.TrackerKind = cliTrackerKind(pb)
	}

	fmPrefix := idPrefix(fm.Tracker.ID)
	if e.settle("tracker.id", fmSource("tracker", fmPrefix), Fact{}) {
		e.IDPrefix, e.IDPrefixOrigin = fmPrefix, DeclaredFrontmatter(fm.origin["tracker"])
	} else {
		// no declared id format: the project's own name settles the prefix,
		// until f10 init writes it down
		if e.IDPrefix = ProjectPrefix(lay.Project); e.IDPrefix != "" {
			e.IDPrefixOrigin = DerivedFrom(lay.Project)
			e.IDPrefixDerived = true
			e.Facts = append(e.Facts, Fact{Key: "tracker.id", Value: e.IDPrefix, Origin: e.IDPrefixOrigin})
		}
	}

	// nothing detects it
	if fm.Tracker.Priority != nil {
		e.PriorityLabels = labelIndex(fm.Tracker.Priority, trackerdriver.Priorities)
		e.Facts = append(e.Facts, Fact{
			Key:    "tracker.priority",
			Value:  levelsShown(fm.Tracker.Priority, trackerdriver.Priorities),
			Origin: DeclaredFrontmatter(fm.origin["tracker"]),
		})
	}

	e.resolveSize(fm)

	// a template check() refuses stays unset, so nothing writes through it.
	// The default needs the kind settled above, and a driver gets none
	// because its titles are its own.
	switch t, err := tasktitle.Parse(fm.Tracker.Title); {
	case fm.Tracker.Title != "" && err == nil:
		e.TitleTemplate = t
		e.Facts = append(e.Facts, Fact{
			Key:    "tracker.title",
			Value:  fm.Tracker.Title,
			Origin: DeclaredFrontmatter(fm.origin["tracker"]),
		})
	case fm.Tracker.Title == "" && e.TrackerKind.HostIssues():
		e.TitleTemplate = tasktitle.Default
		e.Facts = append(e.Facts, Fact{
			Key:    "tracker.title",
			Value:  string(tasktitle.Default),
			Origin: OriginOf(OriginDefault),
		})
	}

	switch {
	case fm.Tracker.Status.Off:
		e.TrackerStatusOff = true
		e.Facts = append(e.Facts, Fact{
			Key:    "tracker.status",
			Value:  "off",
			Origin: DeclaredFrontmatter(fm.origin["tracker"]),
		})
	case fm.Tracker.Status.Words != nil:
		e.TrackerStatus = fm.Tracker.Status.Words
		e.Facts = append(e.Facts, Fact{
			Key:    "tracker.status",
			Value:  mapShown(fm.Tracker.Status.Words),
			Origin: DeclaredFrontmatter(fm.origin["tracker"]),
		})
	}

	if fm.Tracker.Kinds != nil {
		e.TrackerKinds = map[string][]string{}
		for kind, labels := range fm.Tracker.Kinds {
			e.TrackerKinds[kind] = labels
		}

		e.Facts = append(e.Facts, Fact{
			Key:    "tracker.kinds",
			Value:  kindsShown(fm.Tracker.Kinds),
			Origin: DeclaredFrontmatter(fm.origin["tracker"]),
		})
	}

	if !fm.Tracker.Create.IsZero() {
		e.CreateStatus, e.CreateLabels = fm.Tracker.Create.Status, fm.Tracker.Create.Labels
		e.CreateAssignee = strings.TrimSpace(fm.Tracker.Create.Assignee)
		origin := DeclaredFrontmatter(fm.origin["tracker"])

		if shown := createShown(fm.Tracker.Create); shown != "" {
			e.Facts = append(e.Facts, Fact{Key: "tracker.create", Value: shown, Origin: origin})
		}

		// a fact of its own, because it may name a person, which another
		// device is not shown
		if e.CreateAssignee != "" {
			e.Facts = append(e.Facts, Fact{Key: "tracker.create.assignee", Value: e.CreateAssignee, Origin: origin})
		}

		// a driver with no declared kind may serve a tracker with other names
		if e.TrackerKind.HostIssues() && (fmKind != "" || !driverKept(lay)) {
			e.checkLogin()
		}
	}

	if e.TrackerKind == TrackerFiles {
		e.resolveFiles(fm, lay)
	}
}

// FilesClosed is a files tracker's finished word when tracker.status names
// none, so a finished task leaves the open list without an edit by hand.
const FilesClosed = "closed"

// resolveFiles settles a files tracker's directory and finished word. A
// declared dir is relative to the main checkout, so every worktree shares
// one set of tasks, as it shares the storage root.
func (e *Effective) resolveFiles(fm *layered, lay *layout.Layout) {
	if dir := strings.TrimSpace(fm.Tracker.Dir); dir != "" {
		root := cmp.Or(lay.MainRoot, lay.CheckoutRoot)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}

		e.TasksDir = dir
		e.Facts = append(
			e.Facts,
			Fact{Key: "tracker.dir", Value: fm.Tracker.Dir, Origin: DeclaredFrontmatter(fm.origin["tracker"])},
		)
	} else {
		e.TasksDir = lay.StorageRoot.Tasks()
		e.Facts = append(e.Facts, Fact{Key: "tracker.dir", Value: e.TasksDir, Origin: OriginOf(OriginDefault)})
	}

	// off leaves every status to the project's own process, closing included
	if e.TrackerStatus["finished"] == "" && !e.TrackerStatusOff {
		e.TrackerStatus = maps.Clone(e.TrackerStatus)
		if e.TrackerStatus == nil {
			e.TrackerStatus = map[string]string{}
		}

		e.TrackerStatus["finished"] = FilesClosed
		e.Facts = append(
			e.Facts,
			Fact{Key: "tracker.status.finished", Value: FilesClosed, Origin: OriginOf(OriginDefault)},
		)
	}
}

func kindsShown(m map[string]Labels) string {
	pairs := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		pairs = append(pairs, k+": "+cmp.Or(strings.Join(m[k], ", "), "none"))
	}

	return strings.Join(pairs, "; ")
}

func createShown(c CreateDecl) string {
	var shown []string
	if c.Status != "" {
		shown = append(shown, "status: "+c.Status)
	}

	if len(c.Labels) > 0 {
		shown = append(shown, "labels: "+strings.Join(c.Labels, ", "))
	}

	return strings.Join(shown, "; ")
}

func mapShown(m map[string]string) string {
	pairs := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		pairs = append(pairs, k+": "+m[k])
	}

	return strings.Join(pairs, ", ")
}

// DefaultSizeLabels are the host labels that carry a size where tracker.size
// names none, each to its size.
func DefaultSizeLabels() map[string]string {
	out := make(map[string]string, len(trackerdriver.Sizes))
	for _, size := range trackerdriver.Sizes {
		out["size: "+size] = size
	}

	return out
}

// resolveSize settles the labels a size is kept under. Nothing detects them,
// and only a declaration is shown as a fact.
func (e *Effective) resolveSize(fm *layered) {
	d := fm.Tracker.Size
	value := "off"

	switch {
	case d.Off:
		e.SizeOff = true
	case d.Labels != nil:
		e.SizeLabels, e.SizeDeclared = labelIndex(d.Labels, trackerdriver.Sizes), true
		value = levelsShown(d.Labels, trackerdriver.Sizes)
	default:
		e.SizeLabels = DefaultSizeLabels()

		return
	}

	e.Facts = append(e.Facts, Fact{
		Key: "tracker.size", Value: value, Origin: DeclaredFrontmatter(fm.origin["tracker"]),
	})
}

// labelIndex inverts the declared map, each label lower-cased. Levels go
// in vocabulary order and the first keeps a label, so a label check() reports
// under two levels still indexes the same way on every run.
func labelIndex(declared map[string]Labels, levels []string) map[string]string {
	index := map[string]string{}

	for _, level := range levels {
		for _, name := range declared[level] {
			if key := strings.ToLower(name); index[key] == "" {
				index[key] = level
			}
		}
	}

	return index
}

// levelsShown is the map as config prints it, levels in vocabulary order.
func levelsShown(declared map[string]Labels, levels []string) string {
	var shown []string

	for _, level := range levels {
		if names := declared[level]; len(names) > 0 {
			shown = append(shown, level+": "+strings.Join(names, ", "))
		}
	}

	if len(shown) == 0 {
		return "none"
	}

	return strings.Join(shown, "; ")
}

func (e *Effective) resolveHosting(fm *layered) {
	e.MergeMethod = e.scalar(fm, "merge_method")
	e.Catchup = e.scalar(fm, "catchup")
	e.CatchupStacked = e.scalar(fm, "catchup_stacked")
	e.Traces = e.scalar(fm, "traces") == "on"
	e.Lore = e.scalar(fm, "lore")
	e.LoreGate = e.scalar(fm, "lore_gate")

	// the default, off, does not parse, and leaves stale_after off
	if s, err := NewStaleAfter(e.scalar(fm, "stale_after")); err == nil {
		e.StaleAfter = s
	}

	// a bad value is already a problem that stops the command; the default
	// stands in until then
	e.DriverTimeout = trackerdriver.DefaultTimeout
	if d, err := ParseDriverTimeout(e.scalar(fm, "driver_timeout")); err == nil {
		e.DriverTimeout = d
	}

	e.BundleMaxLines = DefaultBundleMaxLines
	if n, err := ParseBundleMaxLines(e.scalar(fm, "bundle_max_lines")); err == nil {
		e.BundleMaxLines = n
	}

	if len(fm.BatchEnv) > 0 {
		e.Facts = append(e.Facts, Fact{
			Key:    "batch_env",
			Value:  strings.Join(fm.BatchEnv, ", "),
			Origin: DeclaredFrontmatter(fm.origin["batch_env"]),
		})
	}

	e.BatchEnv = fm.BatchEnv
}

func (e *Effective) resolveReview(
	fm *layered,
	fmSource func(key, shown string) source,
	declared bool,
	pb *probe.Probes,
) {
	fmReview := reviewFrom(fm.Review)

	switch {
	case e.settle("review", fmSource("review", reviewShown(fmReview)), Fact{}):
		e.Review = fmReview
	default:
		// a CI workflow running the Claude Code action is a remote review
		// detection can name; a declared Review section, even a local-only
		// one, has already said there is none
		if detected := reviewBody(pb); detected != "" && !declared {
			e.Review = parseReview(detected)
			e.Facts = append(
				e.Facts,
				Fact{Key: "review", Value: reviewShown(e.Review), Origin: OriginOf(OriginDetected)},
			)
		}
	}
}

// DriverPaths, in lookup order: this checkout's own, then beside each
// instruction layer, last first, so a worktree finds main's driver where it
// finds main's instructions and one replacing them keeps main's driver out.
func DriverPaths(lay *layout.Layout) []string {
	own := storage.InRepo(lay.CheckoutRoot)
	if outOfTree(lay) {
		own = lay.StorageRoot
	}

	paths := []string{own.Driver()}

	// the edition's layer keeps no driver
	for _, layer := range slices.Backward(lay.ProjectLayers()) {
		if p := filepath.Join(filepath.Dir(layer.Dir), "driver"); !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}

	return paths
}

func driverKept(lay *layout.Layout) bool {
	for _, p := range DriverPaths(lay) {
		if trackerdriver.Find(filepath.Dir(p), "") != nil {
			return true
		}
	}

	return false
}

// OutOfTree says the storage root is ~/.f10/<project>, outside every checkout.
func OutOfTree(lay *layout.Layout) bool { return outOfTree(lay) }

func outOfTree(lay *layout.Layout) bool {
	for _, l := range lay.Layers {
		if l.Label == "out-of-tree" {
			return true
		}
	}

	return false
}

// cliTrackerKind is what the CLI routing implies when nothing declares one.
func cliTrackerKind(pb *probe.Probes) TrackerKind {
	switch pb.CLI.Value {
	case "gh":
		return TrackerGitHub
	case "glab":
		return TrackerGitLab
	}

	return ""
}

// reviewFrom reads the frontmatter's strings with the prose items'
// sub-parsers, so both forms mean the same.
func reviewFrom(d ReviewDecl) Review {
	var (
		kind, reviewer, arrives, trigger, how string
		done, doneText, handled, handledText  string
	)

	if d.Reviewer != "" {
		kind, reviewer = parseReviewer(d.Reviewer)
	}

	if d.Arrives != "" {
		arrives = parseArrives(d.Arrives)
	}

	if d.Trigger != "" {
		trigger, how = parseTrigger(d.Trigger)
	}

	if d.Done != "" {
		doneHalf, handledHalf := splitDoneHandled(d.Done)
		done, doneText = parseDone(doneHalf)
		handled, handledText = parseHandled(handledHalf)
	}

	settled, settledText := parseSettled(d.Settled)

	return Review{
		Reviewer:     reviewer,
		ReviewerKind: kind,
		Arrives:      arrives,
		Trigger:      trigger,
		TriggerHow:   how,
		ManualHow:    manualPart(d.Trigger),
		Done:         done,
		DoneText:     doneText,
		Handled:      handled,
		HandledText:  handledText,
		Settled:      settled,
		SettledText:  settledText,
		settledAs:    d.Settled,
	}
}

func reviewShown(r Review) string {
	if r == (Review{}) {
		return ""
	}

	join := func(parts ...string) string {
		return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " ")
	}

	shown := []string{
		join(r.ReviewerKind, r.Reviewer), r.Arrives, r.Trigger,
		join(r.Done, r.DoneText), join(r.Handled, r.HandledText),
	}

	if r.Settled != "" {
		shown = append(shown, "settled "+join(r.Settled, r.SettledText))
	}

	return strings.Join(shown, ", ")
}
