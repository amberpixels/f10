package doctor

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/ownbinary"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// Check names, in the order Run reports them.
const (
	CheckVersion    = "version"
	CheckScripts    = "scripts"
	CheckHooks      = "hooks"
	CheckStatusline = "statusline"
	CheckHerdr      = "herdr"
	CheckRemote     = "remote"
	CheckHost       = "host"
	CheckDriver     = "driver"
	CheckProject    = "project"
)

// herdrScope is every command that runs inside a Herdr session.
var herdrScope = []string{"start", "forward", "finish"}

// stateScript is the plugin script the status line runs and steps call; finding it on PATH finds the plugin.
func stateScript() string { return edition.Script("state.sh") }

// shimName is the plugin's shim, which resolves and runs the binary. A build names it after its edition.
func shimName() string { return edition.CLI() }

// originSession marks a plugin found on the session's PATH: loaded, so enabled.
const originSession = "this session's PATH"

// statuslineScope is what a statusline problem affects: the badge, nothing a run reads.
var statuslineScope = []string{"status-line segment"}

// A plugin is the install the checks judge: inside a Claude Code session
// the one its PATH reaches, which may be a directory marketplace or a
// --plugin-dir rather than the versioned install, else the recorded install.
type plugin struct {
	Root    string
	Version string
	Origin  string // where Root came from, for the detail lines
	ID      string // <name>@<marketplace>, what the claude CLI takes
}

func inSession(env *Env) bool { return ownbinary.InSession(env.Getenv) }

func resolvePlugin(env *Env, in *install) plugin {
	p := plugin{ID: in.id()}

	if inSession(env) {
		if path, err := env.LookPath(stateScript()); err == nil {
			root := filepath.Dir(gitx.Resolved(filepath.Dir(path)))
			if name, version := readManifest(root); name == pluginName() {
				p.Root, p.Version, p.Origin = root, version, originSession

				return p
			}
		}
	}

	if in != nil {
		p.Root, p.Version, p.Origin = in.InstallPath, in.Version, "installed_plugins.json"
		if _, version := readManifest(in.InstallPath); version != "" {
			p.Version = version
		}
	}

	return p
}

// readManifest is a plugin root's name and the release it runs on: the
// build marker's runtime, as the shim reads it, else plugin.json's version.
func readManifest(root string) (string, string) {
	name, version := readPluginJSON(root)
	if m, err := edition.ReadMarker(root); err == nil && m.Runtime != "" {
		version = m.Runtime
	}

	return name, version
}

// readPluginJSON is the name and version in a plugin root's plugin.json.
func readPluginJSON(root string) (string, string) {
	data, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json"))
	if err != nil {
		return "", ""
	}

	var m struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}

	if json.Unmarshal(data, &m) != nil {
		return "", ""
	}

	return m.Name, m.Version
}

// notInstalled is the result every plugin-side check gives without a plugin.
func notInstalled(name, reason string, p plugin) Result {
	return Result{
		Name:   name,
		Status: StatusProblem,
		Detail: reason,
		Remedy: "claude plugin install " + p.ID,
	}
}

// checkVersion compares the plugin's version with the binary's: the skills
// describe the binary's flags, so the two must be one release.
func checkVersion(env *Env, p plugin, reason string) Result {
	if p.Root == "" {
		return notInstalled(CheckVersion, reason, p)
	}

	// the shim fetches or builds the binary for the plugin's version; a
	// mismatch means some other f10 ran this
	install := "run " + filepath.Join(p.Root, "bin", shimName()) + ", which fetches or builds " + p.Version +
		", in place of the " + edition.CLI() + " earlier on PATH"
	r := Result{Name: CheckVersion}

	switch {
	case env.Version == "" || env.Version == "unknown":
		r.Status, r.Detail, r.Remedy = StatusProblem, "the binary carries no version; plugin "+p.Version, install
	case strings.HasPrefix(env.Version, "devel"):
		r.Status = StatusOK
		r.Detail = "binary is a dev build (" + env.Version + "), not compared with plugin " + p.Version
	case env.Version == p.Version:
		r.Status, r.Detail = StatusOK, "plugin and binary are both "+p.Version
	default:
		r.Status = StatusProblem
		r.Detail = "plugin " + p.Version + ", binary " + env.Version

		r.Remedy = install
		// a terminal does not run the plugin's shim, so its own copy moves
		if !inSession(env) && env.Own != nil {
			if fix := env.Own.Update(p.Version); fix != "" {
				r.Remedy = fix
			}
		}

		if older(p.Version, env.Version) {
			r.Remedy = "claude plugin update " + p.ID + ", then restart Claude Code"
			if !inSession(env) {
				r.Remedy = "claude plugin update " + p.ID + ", then restart any open Claude Code session"
			}
		}
	}

	if r.Status == StatusOK {
		r = checkBuild(env, p, r)
	}

	return r
}

// checkBuild holds the plugin's built skills to this binary's commands. Two
// builds can carry one version: between releases a rebuilt plugin runs the
// last release's cached binary, whose flags its skills no longer describe.
func checkBuild(env *Env, p plugin, r Result) Result {
	if env.Commands == nil {
		return r
	}

	// Only the default edition is compared. Another edition's reference is
	// printed under its own name and cuts, which the build's digest does not
	// follow, and its manifest pins the release that runs it.
	m, err := edition.ReadMarker(p.Root)
	if err != nil || m.Commands == "" || m.Name != edition.DefaultName || !edition.Process().IsDefault() {
		return r
	}

	if env.Commands(m.CutCommands) == m.Commands {
		return r
	}

	r.Status = StatusProblem
	r.Detail += "; the plugin's skills were built by another build of the binary, so they may name commands or flags this one lacks"
	r.Remedy = "run the plugin with the binary it was built with: a release's plugin downloads its own, " +
		"and a plugin built from a checkout needs F10_SHIM_BIN set to that checkout's binary"

	return r
}

// older reports whether version a is below b, comparing the X.Y.Z core; a
// version that does not parse is never older.
func older(a, b string) bool {
	ca, okA := core(a)
	cb, okB := core(b)

	return okA && okB && slices.Compare(ca, cb) < 0
}

func core(v string) ([]int, bool) {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")

	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil, false
	}

	out := make([]int, 0, len(parts))

	for _, s := range parts {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}

		out = append(out, n)
	}

	return out, true
}

// checkScripts lists the plugin's bin/, so a new script is covered without
// naming it, and inside a session checks each resolves there.
func checkScripts(env *Env, p plugin, reason string) Result {
	if p.Root == "" {
		return notInstalled(CheckScripts, reason, p)
	}

	bin := filepath.Join(p.Root, "bin")
	r := Result{Name: CheckScripts}

	entries, err := os.ReadDir(bin)
	if err != nil {
		r.Status, r.Detail, r.Remedy = StatusProblem, bin+" is missing", "claude plugin update "+p.ID

		return r
	}

	var names, broken []string

	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}

		names = append(names, e.Name())

		if fi, err := os.Stat(filepath.Join(bin, e.Name())); err != nil || fi.Mode()&0o111 == 0 {
			broken = append(broken, e.Name())
		}
	}

	if len(broken) > 0 {
		r.Status = StatusProblem
		r.Detail = "not executable in " + bin + ": " + strings.Join(broken, ", ")
		r.Remedy = "claude plugin update " + p.ID

		return r
	}

	if !inSession(env) {
		r.Status = StatusOK
		r.Detail = strconv.Itoa(len(names)) + " scripts in " + bin + "; on PATH inside Claude Code sessions only"

		return r
	}

	for _, name := range names {
		path, err := env.LookPath(name)
		if err != nil {
			r.Status, r.Detail = StatusProblem, name+" is not on this session's PATH"
		} else if !samePath(filepath.Dir(path), bin) {
			r.Status, r.Detail = StatusProblem, name+" resolves to "+path+", not "+bin
		}

		if r.Status == StatusProblem {
			r.Remedy = "restart Claude Code: a session puts the plugin's bin/ on PATH when it starts"
			if name == shimName() && err == nil {
				r.Remedy = "remove " + path + ", or restart Claude Code: the SessionStart hook puts the plugin's bin/ first"
			}

			return r
		}
	}

	r.Status = StatusOK
	r.Detail = strconv.Itoa(len(names)) + " scripts resolve from " + bin + " (" + p.Origin + ")"

	return r
}

// checkHooks tells "not registered" from "registered, but needs a restart".
func checkHooks(env *Env, p plugin, in *install, reason string, set settings) Result {
	if p.Root == "" {
		return notInstalled(CheckHooks, reason, p)
	}

	r := Result{Name: CheckHooks}
	hooksFile := filepath.Join(p.Root, "hooks", "hooks.json")

	var hooks struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}

	switch data, err := os.ReadFile(hooksFile); {
	case in != nil && p.Origin != originSession && !set.Enabled[in.Key]:
		r.Status = StatusProblem
		r.Detail = in.Key + " is installed but not enabled in any settings file"
		r.Remedy = "claude plugin enable " + in.Key

		return r
	case err != nil:
		r.Status, r.Detail, r.Remedy = StatusProblem, hooksFile+" is missing", "claude plugin update "+p.ID

		return r
	case json.Unmarshal(data, &hooks) != nil || len(hooks.Hooks) == 0:
		r.Status, r.Detail, r.Remedy = StatusProblem, hooksFile+" declares no hooks", "claude plugin update "+p.ID

		return r
	}

	restart := "restart Claude Code: hooks load when a session starts"

	started, which, ok := lastStart(env)
	if !ok {
		r.Status, r.Detail, r.Remedy = StatusProblem, "registered, but no session has run the SessionStart hook yet", restart

		return r
	}

	if in != nil {
		if updated, err := time.Parse(time.RFC3339, in.LastUpdated); err == nil && updated.After(started) {
			r.Status = StatusProblem
			r.Detail = "registered, but the plugin changed at " + updated.Local().Format(time.DateTime) +
				", after " + which + " at " + started.Format(time.DateTime)
			r.Remedy = restart

			return r
		}
	}

	r.Status = StatusOK
	r.Detail = strconv.Itoa(len(hooks.Hooks)) + " hook events registered from " + hooksFile

	return r
}

// lastStart is when this session started, by the marker its SessionStart
// hook wrote, else when any session last did, by the statusline symlink
// every start re-points: an older plugin writes no marker.
func lastStart(env *Env) (time.Time, string, bool) {
	if sid := sessionID(env); sid != "" {
		if fi, err := os.Stat(state.StartedPath(stateDir(env), sid)); err == nil {
			return fi.ModTime(), "this session started", true
		}
	}

	if fi, err := os.Lstat(statuslineLink(env)); err == nil {
		return fi.ModTime(), "the last session start", true
	}

	return time.Time{}, "", false
}

// sessionID and stateDir mirror internal/state's Session and Dir over env, so a test can fake them.
func sessionID(env *Env) string {
	sid := env.Getenv("F10_SESSION_ID")
	if sid == "" {
		sid = env.Getenv("CLAUDE_CODE_SESSION_ID")
	}

	return strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') ||
			('0' <= r && r <= '9') {
			return r
		}

		return '_'
	}, sid)
}

func stateDir(env *Env) string {
	if d := env.Getenv("F10_STATE_DIR"); d != "" {
		return d
	}

	return filepath.Join(edition.Process().StateHome(env.Home), "state")
}

func statuslineLink(env *Env) string {
	return filepath.Join(edition.Process().StateHome(env.Home), "statusline")
}

func checkStatusline(env *Env, set settings) Result {
	r := Result{Name: CheckStatusline, Scope: statuslineScope}
	link := statuslineLink(env)

	own := edition.Process().Name() + "/statusline"
	if !strings.Contains(set.StatusLine, own) && !strings.Contains(set.StatusLine, stateScript()) {
		r.Status = StatusProblem
		r.Detail = "statusLine does not run " + link
		r.Remedy = "add the " + edition.CLI() + " segment from docs/statusline.md to statusLine in " + set.User

		return r
	}

	if _, err := os.Stat(link); err != nil {
		r.Status = StatusProblem
		r.Detail = link + " is missing or points at nothing"
		r.Remedy = "start a new Claude Code session: its SessionStart hook relinks it"

		return r
	}

	r.Status = StatusOK
	r.Scope = nil

	r.Detail = "statusLine in " + set.From + " runs " + link
	if !set.Refresh {
		r.Detail += "; set statusLine.refreshInterval to 2 so a new ask shows without waiting for a message"
	}

	return r
}

// checkHerdr is scoped: without Herdr only the commands that open
// workspaces and reach agents stop working.
func checkHerdr(ctx context.Context, env *Env) Result {
	r := Result{Name: CheckHerdr, Scope: herdrScope}

	path, err := env.LookPath("herdr")
	if err != nil {
		r.Status = StatusProblem
		r.Detail = "herdr is not on PATH"
		r.Remedy = "install Herdr from https://herdr.dev"

		return r
	}

	r.Status = StatusOK
	r.Scope = nil

	r.Detail = path + herdrInfo(ctx, env, path)
	if env.Here == nil || !env.Here().Inside {
		r.Detail += "; not inside a Herdr pane, where " + strings.Join(herdrScope, ", ") + " must run"
	}

	return r
}

// herdrPlugin is the herdr plugin behind f10's file-view popup (herdr-f10).
const herdrPlugin = "amberpixels.f10"

// herdrInfo tells a fork build from an upstream one and says whether the
// f10 plugin is linked. It is information only, so a probe that fails or
// times out drops its part and never changes the status.
func herdrInfo(ctx context.Context, env *Env, exe string) string {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()

	var info string

	if res, err := env.Run(ctx, env.Layout.CheckoutRoot, exe, "--version"); err == nil && res.Code == 0 {
		if v := textx.FirstLineTrimmed(res.Stdout); v != "" {
			info += " (" + v + ")"
		}
	}

	res, err := env.Run(ctx, env.Layout.CheckoutRoot, exe, "plugin", "list", "--json", "--plugin="+herdrPlugin)
	if err == nil && res.Code == 0 {
		if plugin, ok := herdrPluginState(res.Stdout); ok {
			info += "; " + plugin
		}
	}

	return info
}

// herdrPluginState reads `herdr plugin list --json`. Only a local source
// counts as linked, because `herdr plugin link` is what gives a plugin one.
func herdrPluginState(out string) (string, bool) {
	var list struct {
		Result struct {
			Plugins []struct {
				ID      string `json:"plugin_id"`
				Enabled bool   `json:"enabled"`
				Source  struct {
					Kind string `json:"kind"`
				} `json:"source"`
			} `json:"plugins"`
		} `json:"result"`
	}
	if json.Unmarshal([]byte(out), &list) != nil {
		return "", false
	}

	for _, p := range list.Result.Plugins {
		if p.ID != herdrPlugin {
			continue
		}

		line := herdrPlugin + " plugin installed"
		if p.Source.Kind == "local" {
			line = herdrPlugin + " plugin linked"
		}

		if !p.Enabled {
			line += ", disabled"
		}

		return line, true
	}

	return herdrPlugin + " plugin not linked", true
}

func checkHost(ctx context.Context, env *Env) Result {
	r := Result{Name: CheckHost}
	pb := env.Probes

	if pb == nil || pb.CLI.Value == "none" {
		r.Status, r.Detail = StatusNotNeeded, "no remote host"
		if pb != nil {
			r.Detail = pb.CLI.Evidence
		}

		return r
	}

	if pb.CLI.Value != "gh" && pb.CLI.Value != "glab" {
		r.Status = StatusProblem
		r.Detail = pb.CLI.Evidence
		r.Remedy = "gh auth login --hostname " + pb.Host + " (GitHub) or glab auth login --hostname " + pb.Host + " (GitLab)"

		return r
	}

	cli := pb.CLI.Value
	if _, err := env.LookPath(cli); err != nil {
		r.Status, r.Detail, r.Remedy = StatusProblem, cli+" is not on PATH", "install "+cli

		return r
	}

	res, err := env.Run(ctx, env.Layout.CheckoutRoot, cli, "auth", "status", "--hostname", pb.Host)
	if err != nil || res.Code != 0 {
		r.Status = StatusProblem
		r.Detail = cli + " is not signed in to " + pb.Host
		r.Remedy = cli + " auth login --hostname " + pb.Host

		return r
	}

	r.Status, r.Detail = StatusOK, cli+" is signed in to "+pb.Host

	return r
}

func checkProject(env *Env) Result {
	r := Result{Name: CheckProject}

	var (
		errs, warnings []string
		errFile        string // the user's file the first error is in
	)

	if env.Facts != nil {
		for _, p := range env.Facts.Problems {
			if p.Error {
				if len(errs) == 0 {
					errFile = p.File
				}

				errs = append(errs, p.Message)
			} else {
				warnings = append(warnings, p.Message)
			}
		}
	}

	// the user's own files are facts too, so a broken one shows even where
	// no project.md is
	noProject := env.Layout == nil || len(env.Layout.ProjectLayers()) == 0
	if noProject && len(errs) == 0 {
		r.Status, r.Detail = StatusNotNeeded, "no project.md here; inferred defaults apply"
		if dir := bakedDir(env.Layout); dir != "" {
			r.Detail = "no project.md here; what the edition bakes in applies (" + filepath.Join(
				dir,
				"project.md",
			) + ")"
		}

		return r
	}

	if len(errs) > 0 {
		r.Status = StatusProblem
		r.Detail = errs[0]

		if len(errs) > 1 {
			r.Detail += " (+" + strconv.Itoa(len(errs)-1) + " more)"
		}

		file := errFile
		if file == "" && !noProject {
			file = projectFile(env.Layout)
		}

		r.Remedy = edition.CLI() + " config shows every fact and its origin"
		if env.Layout != nil && env.Layout.EditionProblem != "" && errs[0] == env.Layout.EditionProblem {
			// no edit of project.md brings a plugin directory back
			r.Remedy = "run any " + edition.CLI() + " command from a session of the installed plugin, or reinstall it"
		} else if file != "" {
			r.Remedy = "edit " + file + "; " + r.Remedy
		}

		return r
	}

	file := projectFile(env.Layout)

	r.Status = StatusOK

	r.Detail = file + " parses"
	if dir := bakedDir(env.Layout); dir != "" {
		r.Detail += ", over what the edition bakes in (" + filepath.Join(dir, "project.md") + ")"
	}
	if len(warnings) > 0 {
		r.Detail += ", " + strconv.Itoa(len(warnings)) + " warning(s) in " + edition.CLI() + " config"
	}

	r.Detail += titleDefaulted(env.Facts)

	return r
}

// titleDefaulted names the tracker.title default a project never declared:
// one upgraded from an f10 without it prefixes new issues and leaves its
// old ones bare until the backfill runs.
func titleDefaulted(eff *facts.Effective) string {
	if eff == nil {
		return ""
	}

	for _, f := range eff.Facts {
		if f.Key == "tracker.title" && f.Origin.Kind == facts.OriginDefault {
			return "; tracker.title defaults to \"" + f.Value + "\": older issues stay bare until " + edition.CLI() + " updates " +
				"them or " + edition.CLI() + " task retitle --all backfills them (--dry-run lists them); declare it, or none, to settle"
		}
	}

	return ""
}

// bakedDir is the layer the edition bakes in, "" with none.
func bakedDir(lay *layout.Layout) string {
	if lay != nil && len(lay.Layers) > 0 && lay.Layers[0].Label == edition.BakedLayer {
		return lay.Layers[0].Dir
	}

	return ""
}

// projectFile is the project.md of the project layer that wins, never the
// one an edition bakes in, which nobody edits in place.
func projectFile(lay *layout.Layout) string {
	layers := lay.ProjectLayers()

	return filepath.Join(layers[len(layers)-1].Dir, "project.md")
}

// driversName is the executable a project's .f10/driver shim runs.
const driversName = "f10-drivers"

// driverScope is what a too-old f10-drivers breaks; every other verb works.
var driverScope = []string{"task create --set"}

// noDriverScope is what a driver-only tracker without a driver breaks; the
// steps still read the task through project.md's fetch adapter.
var noDriverScope = []string{"task", "start"}

// versionTimeout bounds `f10-drivers --version` and the herdr probes, so a hung executable never hangs doctor.
const versionTimeout = 5 * time.Second

// checkDriver reads the version off the f10-drivers the shim runs, not the
// shim: released f10-drivers answers --version only as its sole argument.
func checkDriver(ctx context.Context, env *Env) Result {
	r := Result{Name: CheckDriver}

	if env.Driver == nil {
		r.Status = StatusProblem
		r.Scope = noDriverScope
		r.Detail = "the tracker reads only through a driver, and no .f10/driver was found"
		r.Remedy = "add an executable .f10/driver (docs/driver-contract.md); for Notion, exec f10-drivers notion \"$@\""

		return r
	}

	shim := env.Driver.Path

	exe, named := driversExecutable(env, shim)
	if !named {
		r.Status, r.Detail = StatusOK, "custom driver at "+shim+"; its version is not compared"

		return r
	}

	if exe == "" {
		r.Status = StatusProblem
		r.Detail = shim + " runs " + driversName + ", which is not found"
		r.Remedy = trackerdriver.F10DriversInstall

		return r
	}

	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()

	res, err := env.Run(ctx, env.Driver.Dir, exe, "--version")
	if err != nil {
		r.Status = StatusProblem
		r.Detail = exe + " --version did not run: " + err.Error()
		r.Remedy = trackerdriver.F10DriversInstall

		return r
	}

	// v0.1.0 rejects --version as a usage error; v0.2.0 first answers it
	if res.Code != 0 {
		r.Status = StatusProblem
		r.Scope = driverScope
		r.Detail = driversName + " at " + exe + " predates --version, so it is older than v0.2.0 and below " +
			trackerdriver.MinF10Drivers + " that --set on task create needs"
		r.Remedy = trackerdriver.F10DriversInstall

		return r
	}

	fields := strings.Fields(res.Stdout)
	got := ""

	if len(fields) > 1 {
		got = fields[1]
	}

	switch {
	case !parses(got):
		r.Status = StatusOK
		r.Detail = driversName + " at " + exe + " is a dev build (" + strings.TrimSpace(res.Stdout) +
			"), not compared with " + trackerdriver.MinF10Drivers
	case older(got, trackerdriver.MinF10Drivers):
		r.Status = StatusProblem
		r.Scope = driverScope
		r.Detail = driversName + " " + got + " at " + exe + ", below " + trackerdriver.MinF10Drivers +
			" that --set on task create needs"
		r.Remedy = trackerdriver.F10DriversInstall
	default:
		r.Status, r.Detail = StatusOK, driversName+" "+got+" at "+exe
	}

	return r
}

func parses(v string) bool {
	_, ok := core(v)

	return ok
}

// driversExecutable is the f10-drivers a shim runs, or the shim itself when
// it resolves to one. named false is a custom driver; named with no path is
// an f10-drivers that is not installed.
func driversExecutable(env *Env, shim string) (string, bool) {
	if filepath.Base(gitx.Resolved(shim)) == driversName {
		return shim, true
	}

	f, err := os.Open(shim)
	if err != nil {
		return "", false
	}
	defer f.Close()

	head := make([]byte, 4096) // a shim is a line or two; never read a binary whole
	n, _ := io.ReadFull(f, head)

	for tok := range strings.FieldsSeq(stripComments(string(head[:n]))) {
		tok = os.Expand(strings.Trim(tok, `"'`), env.Getenv)
		if filepath.Base(tok) != driversName {
			continue
		}

		if filepath.IsAbs(tok) {
			if _, err := os.Stat(tok); err != nil {
				return "", true
			}

			return tok, true
		}

		// a bare name: the shim runs under this PATH
		path, err := env.LookPath(driversName)
		if err != nil {
			return "", true
		}

		return path, true
	}

	return "", false
}

// stripComments drops each line's shell comment, the shebang included, so a
// commented-out old exec line never names the executable.
func stripComments(script string) string {
	lines := strings.Split(script, "\n")
	for i, line := range lines {
		before, _, found := strings.Cut(line, "#")
		if found && (before == "" || strings.HasSuffix(before, " ") || strings.HasSuffix(before, "\t")) {
			lines[i] = before
		}
	}

	return strings.Join(lines, "\n")
}
