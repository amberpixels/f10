package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A cell is what one replay run may reach. FT-865 proved the settings it
// writes, and docs/evals.md says what each part closes.
type cell struct {
	home     string
	dir      string   // the run's temp dir, the one place it works in
	shared   []string // the temp dirs a sandboxed command writes to, blocked entry by entry
	closed   []string // the other dirs that hold the user's files, blocked whole
	readable []string // the toolchain outside dir
}

// sharedTemp is the temp dir every sandboxed command can write to. It is a
// variable so the tests list a dir of their own, not this machine's leftovers.
var sharedTemp = "/tmp"

func newCell(ctx context.Context, dir string, readable []string) (cell, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return cell{}, err
	}

	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return cell{}, err
	}

	self, err := os.Executable() // the stand-in's gh is a link to it
	if err != nil {
		return cell{}, err
	}

	c := cell{home: home, dir: dir}
	// Claude's sandbox sets every command's TMPDIR to its own claude-<uid> dir
	for _, t := range []string{sharedTemp, filepath.Join(sharedTemp, "claude-"+strconv.Itoa(os.Getuid()))} {
		if dir, err := filepath.EvalSymlinks(t); err == nil && !slices.Contains(c.shared, dir) {
			c.shared = append(c.shared, dir)
		}
	}

	c.closed = []string{home}
	if tmp, err := filepath.EvalSymlinks(os.TempDir()); err == nil && !slices.Contains(c.shared, tmp) {
		c.closed = append(c.closed, tmp)
	}

	c.readable = []string{self}
	for _, p := range append([]string{".asdf", ".tool-versions", "Library/Application Support/go"}, readable...) {
		c.readable = append(c.readable, filepath.Join(home, p))
	}

	for _, v := range []string{"GOMODCACHE", "GOROOT"} {
		dir, err := goEnv(ctx, v)
		if err != nil {
			return cell{}, err
		}

		c.readable = append(c.readable, dir)
	}

	for i, p := range c.readable {
		if target, err := filepath.EvalSymlinks(p); err == nil {
			c.readable[i] = target
		}
	}

	return c, nil
}

func goEnv(ctx context.Context, name string) (string, error) {
	out, err := exec.CommandContext(ctx, "go", "env", name).Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %w", name, err)
	}

	return strings.TrimSpace(string(out)), nil
}

// blocked is the patterns of what the run may not read. macOS caps a sandbox
// profile at 64 KB and the temp dirs hold thousands of entries, so entries
// share a pattern wherever that cannot catch a file the run makes.
func (c cell) blocked() ([]string, error) {
	keep := append([]string{c.dir}, c.readable...)
	keep = append(keep, c.shared...)

	var out []string

	var walk func(dir string, shared bool) error

	walk = func(dir string, shared bool) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}

		var names, kept []string

		for _, e := range entries {
			path := filepath.Join(dir, e.Name())

			switch {
			case slices.ContainsFunc(keep, func(k string) bool { return within(k, path) }):
				kept = append(kept, e.Name())

				if !slices.Contains(keep, path) {
					if err := walk(path, false); err != nil {
						return err
					}
				}
			default:
				names = append(names, e.Name())
			}
		}

		patterns := cover(names, kept, "")
		if shared {
			own := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !runMakes(n) })
			if len(own) > manyOwn {
				return fmt.Errorf(
					"%s holds %d leftovers of the run's own tools, such as %s, and a sandbox profile has room for %d: remove them",
					dir,
					len(own),
					own[0],
					manyOwn,
				)
			}

			patterns = coverShared(names, slug(filepath.Join(c.dir, "repo")))
		}

		for _, p := range patterns {
			out = append(out, literal(dir, globs)+"/"+p)
		}

		return nil
	}

	for _, dir := range c.closed {
		if err := walk(dir, false); err != nil {
			return nil, err
		}
	}

	for _, dir := range c.shared {
		if err := walk(dir, true); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// cover is the shortest prefixes that match every name and no kept one.
func cover(names, kept []string, prefix string) []string {
	if len(names) == 0 {
		return nil
	}

	// Claude matches a pattern in either case, so G* would close go as well
	keeps := func(k string) bool { return strings.HasPrefix(strings.ToLower(k), strings.ToLower(prefix)) }
	if prefix != "" && !slices.ContainsFunc(kept, keeps) {
		return []string{literal(prefix, globs) + "*"}
	}

	var (
		out    []string
		order  []string
		byNext = map[string][]string{}
	)

	for _, n := range names {
		if n == prefix { // a kept name goes on from it
			out = append(out, literal(n, globs))

			continue
		}

		_, size := utf8.DecodeRuneInString(n[len(prefix):])
		next := n[:len(prefix)+size]

		if byNext[next] == nil {
			order = append(order, next)
		}

		byNext[next] = append(byNext[next], n)
	}

	for _, next := range order {
		out = append(out, cover(byNext[next], kept, next)...)
	}

	return out
}

var digits = regexp.MustCompile(`\d+`)

// coverShared names each entry of a dir the run writes to, so a pattern never
// blocks a file it makes. Two kinds are safe to share one: Claude's per-project
// folders, apart from the run's own, and many names that differ in numbers and
// are not ones the run's tools make (runMakes).
func coverShared(names []string, own string) []string {
	var projects, out []string

	shapes := map[string][]string{}

	for _, n := range names {
		switch {
		case n == own:
		case strings.HasPrefix(n, "-"):
			projects = append(projects, n)
		case n == "golangci-lint.lock": // the run's own lint takes it
		default:
			shape := digits.ReplaceAllString(literal(n, globs), "[0-9]*")
			shapes[shape] = append(shapes[shape], n)
		}
	}

	for shape, members := range shapes {
		if len(members) > manyAlike && !slices.ContainsFunc(members, runMakes) {
			out = append(out, shape)

			continue
		}

		for _, n := range members {
			out = append(out, literal(n, globs))
		}
	}

	return append(append(out, graders...), cover(projects, []string{own}, "-")...)
}

// graders are the dirs evals/replay makes, which may hold a merged tree. They
// are closed whether or not one is there yet, as a check may start mid-run.
var graders = []string{"replay.*"}

// manyAlike is how many entries must differ in numbers alone to share a pattern.
const manyAlike = 20

// manyOwn is how many leftovers of the run's own tools one shared dir may hold.
// Each takes a rule of its own, and thousands pass the profile's cap, where
// every command fails. 500 is a guess well under that, not a measured limit.
const manyOwn = 500

// gitIndex is the scratch index a snapshot of the tree is taken through.
var gitIndex = regexp.MustCompile(`^index-\d+$`)

// runMakes says whether the run's tools make names like this one: the Go
// toolchain's, a test's (TestName123, f10-test-1), this repo's own (f10d123,
// f10-pr-body-1.md) and a snapshot's index. Claude matches a rule in either
// case, so the name is read in lower case.
func runMakes(name string) bool {
	name = strings.ToLower(name)

	return strings.Contains(name, "test") || strings.Contains(name, "build") ||
		strings.HasPrefix(name, "f10") || gitIndex.MatchString(name)
}

// slug is the name Claude gives a project's folder.
func slug(path string) string {
	return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(path, "-")
}

// within says whether path is dir or under it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// globs are the characters both the sandbox and the Read rules match as a pattern.
const globs = `*?[]`

// literal turns the characters a rule reads as a pattern into ones that match
// any single character.
func literal(path, special string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(special, r) {
			return '?'
		}

		return r
	}, path)
}

// settings is the run's --settings: the sandbox for commands, and the same
// paths denied to Claude's own file tools, which the sandbox does not cover.
func (c cell) settings() ([]byte, error) {
	blocked, err := c.blocked()
	if err != nil {
		return nil, err
	}

	deny := []string{"WebFetch", "WebSearch", "mcp__*"}
	for _, p := range blocked {
		// a rule covers what is under its path as well
		deny = append(deny, "Read(/"+literal(p, `(){}!\,`)+")")
	}

	// Bash because a command of several parts is refused otherwise, and Read for
	// what commands may read anyway, since nobody is there to grant it
	allow := []string{"Bash"}
	for _, p := range append([]string{c.dir}, c.readable...) {
		allow = append(allow, "Read(/"+literal(p, globs+`(){}!\,`)+"/**)")
	}

	return json.MarshalIndent(map[string]any{
		"plansDirectory": filepath.Join(c.dir, "plans"),
		"sandbox": map[string]any{
			"enabled":                  true,
			"failIfUnavailable":        true,
			"allowUnsandboxedCommands": false,
			"autoAllowBashIfSandboxed": true,
			"filesystem": map[string]any{
				// closed dirs go in whole, so an entry made later is closed too
				"denyRead":   append(slices.Clone(c.closed), blocked...),
				"allowRead":  append([]string{c.dir}, c.readable...),
				"allowWrite": append([]string{c.dir}, c.shared...),
			},
			"network": map[string]any{
				"strictAllowlist": true, "allowedDomains": []string{},
				"deniedDomains":     []string{"github.com", "*.github.com", "*.githubusercontent.com"},
				"allowLocalBinding": true, "allowUnixSockets": append([]string{"/tmp", c.dir}, c.shared...),
			},
		},
		"permissions": map[string]any{"deny": deny, "allow": allow},
	}, "", " ")
}

// writeSettings lists the blocked entries anew and writes the settings beside
// the run's dir. The file exists before the listing, so it is blocked as well.
func (c cell) writeSettings() (string, error) {
	f, err := os.CreateTemp("", "f10eval-settings-")
	if err != nil {
		return "", err
	}

	body, err := c.settings()
	if err == nil {
		_, err = f.Write(body)
	}

	return f.Name(), errors.Join(err, f.Close())
}

// passedEnv is all a replay takes from the caller's environment.
var passedEnv = []string{"HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", apiKeyEnv}

// replayEnvs are a replay's three environments. The setup commands get tools,
// which has the network. The checks get grade, which is tools offline. The run
// gets run, which is grade with f10's own dirs moved under tmp.
type replayEnvs struct{ tools, grade, run []string }

func newReplayEnvs(ctx context.Context, environ []string, tmp string) (replayEnvs, error) {
	var env []string

	home := ""

	for _, kv := range environ {
		name, v, _ := strings.Cut(kv, "=")
		if name == "HOME" {
			home = v
		}

		if slices.Contains(passedEnv, name) {
			env = append(env, kv)
		}
	}

	mod, err := goEnv(ctx, "GOMODCACHE")
	if err != nil {
		return replayEnvs{}, err
	}

	gitconfig := filepath.Join(tmp, "gitconfig")
	if err := os.WriteFile(
		gitconfig,
		[]byte("[user]\n\tname = f10 eval\n\temail = eval@f10.invalid\n"),
		0o600,
	); err != nil {
		return replayEnvs{}, err
	}

	// the caller's PATH may name an installed f10
	path := []string{
		filepath.Join(home, ".local", "bin"), filepath.Join(home, ".asdf", "shims"),
		"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin",
	}

	tools := append(slices.Clone(claudeEnv(env)), "LANG=en_US.UTF-8", "TERM=dumb",
		"PATH="+strings.Join(path, string(os.PathListSeparator)),
		"GIT_CONFIG_GLOBAL="+gitconfig, "GIT_CONFIG_NOSYSTEM=1",
		"GOENV=off", "GOMODCACHE="+mod, "GOCACHE="+filepath.Join(tmp, "gocache"),
		"GOLANGCI_LINT_CACHE="+filepath.Join(tmp, "gocache", "lint"))

	// the module cache as the proxy, so a pkg@latest resolves with no network
	grade := append(slices.Clone(tools),
		"GOPROXY=file://"+filepath.Join(mod, "cache", "download"), "GOSUMDB=off", "GOFLAGS=-mod=readonly")

	run, err := sandbox(grade, tmp, "")

	return replayEnvs{tools: tools, grade: withoutKey(grade), run: run}, err
}

// withoutKey drops the API key, which no check needs.
func withoutKey(env []string) []string {
	return slices.DeleteFunc(
		slices.Clone(env),
		func(kv string) bool { return strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") },
	)
}
