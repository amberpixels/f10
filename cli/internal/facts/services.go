package facts

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ServiceDecl is one service under the frontmatter's services key: a
// command the project runs while a task is worked on, such as its web app.
type ServiceDecl struct {
	Command string `yaml:"command,omitempty"`
	// Port is `task`, `free`, a number, or empty for a service that listens
	// on none.
	Port string `yaml:"port,omitempty"`
	// PortBase is nil when none is declared, since 0 is a base of its own:
	// the task's number as it is.
	PortBase *int `yaml:"port_base,omitempty"`
	// Ready is `port`, `http <path>` or `log <pattern>`.
	Ready string            `yaml:"ready,omitempty"`
	Scope string            `yaml:"scope,omitempty"`
	Dir   string            `yaml:"dir,omitempty"`
	Env   map[string]string `yaml:"env,omitempty"`
}

// How a service's port is chosen.
const (
	PortNone  = ""
	PortTask  = "task"
	PortFree  = "free"
	PortFixed = "fixed"
)

// How a service is known to be ready.
const (
	ReadyRunning = ""
	ReadyPort    = "port"
	ReadyHTTP    = "http"
	ReadyLog     = "log"
)

// The words services.<name>.scope takes.
const (
	ServiceScopeTask   = "task"
	ServiceScopeShared = "shared"
)

// DefaultPortBase is the base of a `port: task` service that names none.
const DefaultPortBase = 3000

// PortRange is how many ports a `port: task` service spans above its base:
// a task's number wraps at it.
const PortRange = 1000

// The ports a task's own number can be under `port_base: 0`. Those below
// need root on most systems.
const (
	minNumberPort = 1024
	maxPort       = 65535
)

// A Service is one declared service, settled.
type Service struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	// PortKind is one of the Port* words. Port is the fixed number, or the
	// base of a task port, where 0 is the task's number as it is.
	PortKind string `json:"portKind,omitempty"`
	Port     int    `json:"port,omitempty"`
	// ReadyKind is one of the Ready* words, and ReadyArg its path or pattern.
	ReadyKind string            `json:"readyKind,omitempty"`
	ReadyArg  string            `json:"readyArg,omitempty"`
	Shared    bool              `json:"shared,omitempty"`
	Dir       string            `json:"dir,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
}

// PortFor is the port the service takes for a task whose tracker number is
// number. It answers false when the port is not known ahead of the start,
// which is a free port, or a task port for a task with no number or, under
// base 0, with a number that cannot be a port.
func (s Service) PortFor(number int) (int, bool) {
	switch s.PortKind {
	case PortFixed:
		return s.Port, true
	case PortTask:
		if number <= 0 {
			return 0, false
		}

		if s.Port == 0 {
			return number, number >= minNumberPort && number <= maxPort
		}

		return s.Port + number%PortRange, true
	}

	return 0, false
}

// ServiceNamed is the declared service called name.
func (e *Effective) ServiceNamed(name string) (Service, bool) {
	for _, s := range e.Services {
		if s.Name == name {
			return s, true
		}
	}

	return Service{}, false
}

// serviceNameRe is a pane label's rule, since a service's log can be shown
// in a pane named after it.
var serviceNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func checkServiceName(name string) error {
	if !serviceNameRe.MatchString(name) {
		return errors.New("the name takes 1-32 lowercase letters, digits, - or _")
	}

	return nil
}

// settle reads one declaration. Its error names what is wrong with it.
func (d ServiceDecl) settle(name string) (Service, error) {
	s := Service{Name: name, Command: strings.TrimSpace(d.Command), Dir: d.Dir, Env: d.Env}

	if err := checkServiceName(name); err != nil {
		return s, inField(fieldName, err)
	}

	if s.Command == "" {
		return s, inField("command", errors.New("command: is missing"))
	}

	switch d.Scope {
	case "", ServiceScopeTask:
	case ServiceScopeShared:
		s.Shared = true
	default:
		return s, inField(
			"scope",
			fmt.Errorf("scope: %q is not one of %s, %s", d.Scope, ServiceScopeTask, ServiceScopeShared),
		)
	}

	if err := d.settlePort(&s); err != nil {
		field, _, _ := strings.Cut(err.Error(), ":") // port or port_base, which the words open with

		return s, inField(field, err)
	}

	if err := d.settleReady(&s); err != nil {
		return s, inField("ready", err)
	}

	if d.Dir != "" && !filepath.IsLocal(d.Dir) {
		return s, inField("dir", fmt.Errorf("dir: %q leaves the checkout", d.Dir))
	}

	for _, key := range slices.Sorted(maps.Keys(d.Env)) {
		if !envNameRe.MatchString(key) {
			return s, inField("env", fmt.Errorf("env: %q is not a variable name", key))
		}
	}

	return s, nil
}

func (d ServiceDecl) settlePort(s *Service) error {
	port := strings.TrimSpace(d.Port)

	if d.PortBase != nil && port != PortTask {
		return errors.New("port_base: only a `port: task` service has a base")
	}

	switch port {
	case "":
		return nil
	case PortFree:
		s.PortKind = PortFree

		return nil
	case PortTask:
		if s.Shared {
			return errors.New("port: task needs a task, and a shared service has none: use free or a number")
		}

		s.PortKind, s.Port = PortTask, DefaultPortBase
		if d.PortBase != nil {
			s.Port = *d.PortBase
		}

		if s.Port < 0 || s.Port+PortRange-1 > maxPort {
			return fmt.Errorf("port_base: %d is not a base with %d ports above it", s.Port, PortRange)
		}

		return nil
	}

	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > maxPort {
		return fmt.Errorf("port: %q is not %s, %s or a port number", d.Port, PortTask, PortFree)
	}

	s.PortKind, s.Port = PortFixed, n

	return nil
}

func (d ServiceDecl) settleReady(s *Service) error {
	kind, arg, _ := strings.Cut(strings.TrimSpace(d.Ready), " ")
	arg = strings.TrimSpace(arg)

	switch kind {
	case "":
		if s.PortKind != PortNone {
			s.ReadyKind = ReadyPort
		}

		return nil
	case ReadyPort:
		if arg != "" {
			return errors.New("ready: port takes nothing after it")
		}
	case ReadyHTTP:
		if !strings.HasPrefix(arg, "/") {
			return errors.New("ready: http takes a path, such as `http /up`")
		}
	case ReadyLog:
		if arg == "" {
			return errors.New("ready: log takes a pattern")
		}

		if _, err := regexp.Compile(arg); err != nil {
			return fmt.Errorf("ready: the pattern does not compile: %w", err)
		}

		s.ReadyKind, s.ReadyArg = ReadyLog, arg

		return nil
	default:
		return fmt.Errorf("ready: %q is not %s, `%s <path>` or `%s <pattern>`", d.Ready, ReadyPort, ReadyHTTP, ReadyLog)
	}

	if s.PortKind == PortNone {
		return fmt.Errorf("ready: %s needs a port, and the service declares none", kind)
	}

	s.ReadyKind, s.ReadyArg = kind, arg

	return nil
}

// checkServices reports each service that does not settle, and two that
// would ask for the same port.
func checkServices(decls map[string]ServiceDecl) []string {
	var bad []string

	for _, w := range serviceMistakes(decls) {
		// a clash of two is a mistake at each of them and one line
		if !slices.Contains(bad, w.Line) {
			bad = append(bad, w.Line)
		}
	}

	return bad
}

func serviceMistakes(decls map[string]ServiceDecl) []Wrong {
	var bad []Wrong

	settled := settleServices(decls, func(name string, err error) {
		for _, m := range In("services."+name, err) {
			bad = append(bad, Wrong{Mistake: m, Line: m.Setting + ": " + m.Text})
		}
	})

	clash := func(a, b Service, field, format string, args ...any) {
		text := fmt.Sprintf(format, append([]any{a.Name, b.Name}, args...)...)
		for _, s := range []Service{a, b} {
			bad = append(bad, Wrong{
				Setting: "services." + s.Name, Step: -1, Field: field, Text: text,
				Line: "services: " + text,
			})
		}
	}

	for i, a := range settled {
		for _, b := range settled[i+1:] {
			switch {
			case a.PortKind == PortFixed && b.PortKind == PortFixed && a.Port == b.Port:
				clash(a, b, "port", "%s and %s both take port %d", a.Port)
			case a.PortKind != PortTask || b.PortKind != PortTask:
			case a.Port == 0 && b.Port == 0:
				clash(a, b, "port_base", "%s and %s would both take the task's number as their port: "+
					"only one may have port_base 0")
			case a.Port == 0 || b.Port == 0:
				// they meet for some numbers alone, and the start refuses a taken port
			case abs(a.Port-b.Port) < PortRange:
				clash(
					a,
					b,
					"port_base",
					"%s and %s would take the same port in every task: give each a port_base %d apart",
					PortRange,
				)
			}
		}
	}

	return bad
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}

// settleServices is every declaration that settles, by name. failed gets
// each one that does not.
func settleServices(decls map[string]ServiceDecl, failed func(name string, err error)) []Service {
	var out []Service

	for _, name := range slices.Sorted(maps.Keys(decls)) {
		s, err := decls[name].settle(name)
		if err != nil {
			if failed != nil {
				failed(name, err)
			}

			continue
		}

		out = append(out, s)
	}

	return out
}

// resolveServices records the services key, one fact per service.
func (e *Effective) resolveServices(fm *layered) {
	e.Services = settleServices(fm.Services, nil)

	for _, s := range e.Services {
		e.Facts = append(e.Facts, Fact{
			Key: "services." + s.Name, Value: s.shown(), Origin: DeclaredFrontmatter(fm.origin["services."+s.Name]),
		})
	}
}

// shown is the service in one line, for `config`.
func (s Service) shown() string {
	parts := []string{s.Command}

	switch s.PortKind {
	case PortTask:
		if s.Port == 0 {
			parts = append(parts, "port: task number")
		} else {
			parts = append(parts, fmt.Sprintf("port: task from %d", s.Port))
		}
	case PortFree:
		parts = append(parts, "port: free")
	case PortFixed:
		parts = append(parts, fmt.Sprintf("port: %d", s.Port))
	}

	if s.ReadyKind != ReadyRunning {
		parts = append(parts, strings.TrimSpace("ready: "+s.ReadyKind+" "+s.ReadyArg))
	}

	if s.Shared {
		parts = append(parts, "shared")
	}

	return strings.Join(parts, "; ")
}
