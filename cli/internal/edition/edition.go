// Package edition is f10 under an edition's name, at build time and at run
// time. The build (Spec, Build) renders f10's plugin source into a plugin
// directory under an edition's name and skill set. The source is itself the
// default edition, so names carry no markers and the build rewrites them by
// context. Only skill conditionals are written as fences (docs/editions.md).
// At run time (Edition) one binary learns the plugin's name, which Claude Code
// makes the skill prefix, and takes every visible name from it. The repo's
// .f10/, the protocol formats and the F10_* variables never change with it.
package edition

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Env is the variable the plugin's shim sets from the manifest's name.
const Env = "F10_EDITION"

// Header carries a caller's edition into the daemon, which serves every
// edition on the machine and so has none of its own for a call.
const Header = "F10-Edition"

// An Edition is a plugin's name and what its build cut. The zero value is
// the default edition with nothing cut.
type Edition struct {
	name string
	// sorted comma lists, so an Edition compares with ==
	cutSkills, cutCommands string
}

// Default is the edition f10 ships as.
var Default = Edition{name: "f10"}

// a plugin name Claude Code accepts, bounded, since it is typed into agents
var shape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Parse is the edition s names. An empty s is the default.
func Parse(s string) (Edition, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Default, nil
	}

	if !shape.MatchString(s) {
		return Edition{}, fmt.Errorf(
			"edition %q is not a plugin name: lowercase letters, digits and -, a letter first",
			s,
		)
	}

	return Edition{name: s}, nil
}

// Name is the plugin's name.
func (e Edition) Name() string {
	if e.name == "" {
		return Default.name
	}

	return e.name
}

// CLI is the command name, the plugin's name, since the build names its shim after it.
func (e Edition) CLI() string { return e.Name() }

// Script is a script in the plugin's bin/, which the build names after the
// edition too: Script("state.sh") is `f10-state.sh`.
func (e Edition) Script(suffix string) string { return e.Name() + "-" + suffix }

// Prefix is the skill-name prefix Claude Code reports: `f10:`.
func (e Edition) Prefix() string { return e.Name() + ":" }

// Skill is the typed command for a skill: `/f10:ship`.
func (e Edition) Skill(skill string) string { return e.SkillPrefix() + skill }

// SkillPrefix is what a typed skill starts with: `/f10:`.
func (e Edition) SkillPrefix() string { return "/" + e.Prefix() }

// StateHome is the edition's per-user dir, home/.claude/<name>. It holds the
// run state, the inbox, the binary cache and the status-line link, which two
// editions on one machine never share.
func (e Edition) StateHome(home string) string { return filepath.Join(home, ".claude", e.Name()) }

// IsDefault is true for the f10 edition.
func (e Edition) IsDefault() bool { return e.Name() == Default.name }

var process = struct {
	sync.RWMutex

	e Edition
}{e: Default}

// SetProcess records the edition this process runs as, once at startup.
func SetProcess(e Edition) {
	process.Lock()
	defer process.Unlock()

	process.e = e
}

// Process is the edition this process runs as.
func Process() Edition {
	process.RLock()
	defer process.RUnlock()

	return process.e
}

type key struct{}

// With carries e for the calls ctx reaches.
func With(ctx context.Context, e Edition) context.Context { return context.WithValue(ctx, key{}, e) }

// From is the edition ctx carries, else the process's.
func From(ctx context.Context) Edition {
	if e, ok := ctx.Value(key{}).(Edition); ok {
		return e
	}

	return Process()
}

// Of reads a recorded name, an empty or invalid one as the default, since
// a record written before editions existed is f10's.
func Of(name string) Edition {
	e, err := Parse(name)
	if err != nil {
		return Default
	}

	return e
}

// A Doer sends a request: an *http.Client, or a Connect client's transport.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client is c sending e in the Header on every request, so the daemon
// answers in the caller's edition, not its own.
func Client(c Doer, e Edition) Doer { return carrier{next: c, e: e} }

type carrier struct {
	next Doer
	e    Edition
}

func (c carrier) Do(req *http.Request) (*http.Response, error) {
	if req.Header.Get(Header) == "" {
		req = req.Clone(req.Context())
		req.Header.Set(Header, c.e.Name())

		if c.e.cutSkills != "" {
			req.Header.Set(CutSkillsHeader, c.e.cutSkills)
		}
	}

	return c.next.Do(req)
}

// Middleware carries a request's Header, with its cut skills, into its
// context. A request with none, or an invalid one, keeps the process's
// edition.
func Middleware(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Get(Header); v != "" {
			if e, err := Parse(v); err == nil {
				e = e.WithCuts(SplitList(r.Header.Get(CutSkillsHeader)), nil)
				r = r.WithContext(With(r.Context(), e))
			}
		}

		h.ServeHTTP(w, r)
	})
}

// CLI is the process edition's command name, for user-facing text.
func CLI() string { return Process().CLI() }

// Script is the process edition's bin/ script of that suffix.
func Script(suffix string) string { return Process().Script(suffix) }

// SkillPrefix is the process edition's typed skill prefix: `/f10:`.
func SkillPrefix() string { return Process().SkillPrefix() }

// Claim is the edition a repo's project.md names (its `edition:` key) and
// whether it differs from running. An empty or invalid name claims nothing.
func Claim(claimed string, running Edition) (Edition, bool) {
	if strings.TrimSpace(claimed) == "" {
		return Edition{}, false
	}

	c, err := Parse(claimed)
	if err != nil {
		return Edition{}, false
	}

	return c, c.Name() != running.Name()
}
