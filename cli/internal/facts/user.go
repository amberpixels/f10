package facts

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// The user's own files are the first layer under every project's, so a key
// a project sets wins over the user's, and the user's over the built-ins.
// Only `f10 config set` and `unset` write them, and only what they are told.
const (
	UserAgentsFile = "agents.md" // the user's default agent profiles
	UserPacesFile  = "paces.md"  // the user's paces and default pace
	UserInboxFile  = "inbox.md"  // how f10 reaches the user: the notify command and the reports mode
)

// The reports modes: where a batch's end and halts go beyond the status line.
const (
	ReportsStatus = "status" // the status line alone, with a notification for a halt
	ReportsNotify = "notify" // a notification for a batch's end too
	ReportsPane   = "pane"   // a prompt typed into the pane that started the batch
)

// ReportModes is the reports key's vocabulary.
var ReportModes = []string{ReportsStatus, ReportsNotify, ReportsPane}

// UserInbox is ~/.f10/inbox.md's frontmatter. It is decoded with unknown
// keys refused, so every reader of the file shares this one struct.
type UserInbox struct {
	// Notify runs per event through sh, {task}, {question}, {event} and
	// {url} standing for shell variables; "off" runs nothing, empty the
	// default notifier
	Notify  string `yaml:"notify"`
	Reports string `yaml:"reports"`
}

type userAgents struct {
	Agents map[string]string `yaml:"agents"`
}

type userPaces struct {
	Paces   map[string]Pace `yaml:"paces"`
	Pace    string          `yaml:"pace"`
	Ceiling any             `yaml:"ceiling"` // refused: a cap is the project's to set
}

// mergeUser lays the user's files in dir under every project layer. A file
// with a problem adds nothing, since a run must not go on a half-read map;
// "" is no user layer.
func (l *layered) mergeUser(dir string, files Files) []Problem {
	if dir == "" {
		return nil
	}

	var problems []Problem

	fail := func(file, format string, args ...any) {
		problems = append(problems, Problem{Error: true, File: file, Message: fmt.Sprintf(format, args...)})
	}

	var agents userAgents
	if path, ok, err := files.readUser(dir, UserAgentsFile, &agents); err != nil {
		fail(path, "%v", err)
	} else if ok {
		if err := checkUserAgents(agents.Agents); err != nil {
			fail(path, "%s: %v", path, err)
		} else {
			l.mergeUserLayer(Declared{Agents: agents.Agents}, path, files)
		}
	}

	var paces userPaces
	if path, ok, err := files.readUser(dir, UserPacesFile, &paces); err != nil {
		fail(path, "%v", err)
	} else if ok {
		if bad := checkUserPaces(paces); len(bad) > 0 {
			fail(path, "%s: %s", path, strings.Join(bad, "; "))
		} else {
			l.mergeUserLayer(Declared{Paces: paces.Paces, Pace: paces.Pace}, path, files)
		}
	}

	var inbox UserInbox
	if path, ok, err := files.readUser(dir, UserInboxFile, &inbox); err != nil {
		fail(path, "%v", err)
	} else if ok && inbox.Reports != "" {
		if !slices.Contains(ReportModes, inbox.Reports) {
			fail(path, "%s: reports: %q is not one of %s", path, inbox.Reports, strings.Join(ReportModes, ", "))
		} else {
			l.mergeUserLayer(Declared{Reports: inbox.Reports}, path, files)
		}
	}

	return problems
}

// UserFacts is what agents.md, paces.md and inbox.md in dir set for every
// project, as one fact per key, with the problems that keep a file unread.
// It says what the files hold, before any project lays its own over them.
func UserFacts(dir string) ([]Fact, []Problem) {
	var l layered

	problems := l.mergeUser(dir, nil)

	var out []Fact

	for _, key := range slices.Sorted(maps.Keys(l.Agents)) {
		out = append(out, Fact{Key: "agents." + key, Value: l.Agents[key], Origin: l.originOf("agents." + key)})
	}

	for _, name := range slices.Sorted(maps.Keys(l.Paces)) {
		p := l.Paces[name]
		if p.Empty() {
			out = append(out, Fact{Key: "paces." + name, Value: emptyPace, Origin: l.originOf("paces." + name)})
		}

		for _, step := range p.Keys() {
			key := "paces." + name + "." + step
			out = append(out, Fact{Key: key, Value: p.Shown(step), Origin: l.originOf(key)})
		}
	}

	if l.Pace != "" {
		out = append(out, Fact{Key: "pace", Value: l.Pace, Origin: l.originOf("pace")})
	}

	if l.Reports != "" {
		out = append(out, Fact{Key: "reports", Value: l.Reports, Origin: l.originOf("reports")})
	}

	return out, problems
}

func (l *layered) mergeUserLayer(d Declared, path string, files Files) {
	if data, err := files.read(path); err == nil {
		l.keep(path, data)
	}

	if l.user == nil {
		l.user = map[string]string{}
	}

	l.user[path] = path
	l.merge(d, path)
}

// keep holds a file's own YAML under its layer's label, so a value can be
// read back as it is written.
func (l *layered) keep(label string, data []byte) {
	block, _, _ := layout.SplitFrontmatter(data)

	root, err := yamledit.Parse(block)
	if err != nil || root == nil {
		return
	}

	if l.written == nil {
		l.written = map[string]*yaml.Node{}
	}

	l.written[label] = root
}

// Files is text to read in place of what a path holds, for a check of a
// file before it is written. Nil reads every file from disk.
type Files map[string][]byte

func (f Files) read(path string) ([]byte, error) {
	if data, ok := f[path]; ok {
		return data, nil
	}

	return os.ReadFile(path)
}

// ReadUserFile decodes the frontmatter of the user's file in dir into cfg,
// refusing an unknown key as project.md does; ok is false for a missing
// file or one with no frontmatter, which leaves cfg as it was.
func ReadUserFile(dir, file string, cfg any) (string, bool, error) {
	return Files(nil).readUser(dir, file, cfg)
}

func (f Files) readUser(dir, file string, cfg any) (string, bool, error) {
	path := filepath.Join(dir, file)

	data, err := f.read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, false, nil
	}

	if err != nil {
		return path, false, err
	}

	ok, err := DecodeUserFile(path, data, cfg)

	return path, ok, err
}

// DecodeUserFile is ReadUserFile for text that is at hand.
func DecodeUserFile(path string, data []byte, cfg any) (bool, error) {
	block, _, ok := layout.SplitFrontmatter(data)
	if !ok {
		return false, nil
	}

	dec := yaml.NewDecoder(bytes.NewReader(block))
	dec.KnownFields(true)

	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("%s: %w", path, err)
	}

	return true, nil
}

// checkUserAgents is the first key or profile the vocabulary refuses. The
// user's file serves every project, so a key may name a step no flow has.
func checkUserAgents(agents map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(agents)) {
		if err := CheckAgentKey(key, nil); err != nil {
			return err
		}

		if _, err := agentctl.ParseProfile(agents[key]); err != nil {
			return fmt.Errorf("agents.%s: %w", key, err)
		}
	}

	return nil
}

func checkUserPaces(cfg userPaces) []string {
	var bad []string
	if cfg.Ceiling != nil {
		bad = append(bad, "ceiling: a ceiling is the project's, declared in project.md; here it would just be a pace")
	}

	for _, name := range slices.Sorted(maps.Keys(cfg.Paces)) {
		bad = append(bad, CheckPace(name, cfg.Paces[name])...)
	}

	return bad
}
