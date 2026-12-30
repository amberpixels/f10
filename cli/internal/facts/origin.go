package facts

import (
	"fmt"
	"strings"
	"time"
)

// OriginKind is where an effective value came from.
type OriginKind string

// The kinds an origin can have.
const (
	OriginDeclared OriginKind = "declared"
	OriginDetected OriginKind = "detected"
	OriginDefault  OriginKind = "default"
	OriginAbsent   OriginKind = "absent"
	// OriginJudgment is guidance the probe could not turn into commands
	OriginJudgment OriginKind = "judgment"
	// OriginDerived is a task id prefix taken from the project's name
	OriginDerived OriginKind = "derived"
	// OriginBuiltin is a pace dial f10 ships
	OriginBuiltin OriginKind = "built-in"
	// OriginSavedDay is a calendar that is on because the project planned by
	// the day before the key existed
	OriginSavedDay OriginKind = "from a saved Day"
)

// An Origin is an effective value's provenance. Readers ask it what it
// means; only String formats it, so printers and JSON show one wording.
type Origin struct {
	Kind        OriginKind
	Layer       string // declared: "main", "worktree", "user", or "main + worktree"
	Detail      string // declared: the file a user layer came from; derived: the project's name
	Frontmatter bool   // declared in project.md's frontmatter, not its prose
}

// OriginOf is an origin with no layer: detected, default, judgment, absent.
func OriginOf(kind OriginKind) Origin { return Origin{Kind: kind} }

// DeclaredIn is a prose section a layer's project.md wrote.
func DeclaredIn(layer string) Origin { return Origin{Kind: OriginDeclared, Layer: layer} }

// DeclaredFrontmatter is a key a layer's frontmatter set.
func DeclaredFrontmatter(layer string) Origin {
	return Origin{Kind: OriginDeclared, Layer: layer, Frontmatter: true}
}

// userLayer is the layer the user's own files declare in.
const userLayer = "user"

// DeclaredByUser is a value the user's own file at path set.
func DeclaredByUser(path string) Origin {
	return Origin{Kind: OriginDeclared, Layer: userLayer, Detail: path}
}

// DerivedFrom is a task id prefix the project's name gave.
func DerivedFrom(project string) Origin { return Origin{Kind: OriginDerived, Detail: project} }

// Declared says a project.md layer or the user's file set the value.
func (o Origin) Declared() bool { return o.Kind == OriginDeclared }

// ByUser says the user's own file set the value, for every project.
func (o Origin) ByUser() bool { return o.Declared() && o.Layer == userLayer }

func (o Origin) String() string {
	switch o.Kind {
	case OriginDeclared:
		parts := []string{o.Layer}
		if o.Detail != "" {
			parts = append(parts, o.Detail)
		}

		if o.Frontmatter {
			parts = append(parts, "frontmatter")
		}

		return "declared (" + strings.Join(parts, ", ") + ")"
	case OriginDerived:
		return "derived from project name " + o.Detail
	default:
		return string(o.Kind)
	}
}

// MarshalText keeps the JSON an origin's printed form.
func (o Origin) MarshalText() ([]byte, error) { return []byte(o.String()), nil }

// UnmarshalText reads String's form back, for JSON that f10 itself wrote.
func (o *Origin) UnmarshalText(text []byte) error {
	s := string(text)

	switch {
	case strings.HasPrefix(s, "declared (") && strings.HasSuffix(s, ")"):
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(s, "declared ("), ")"), ", ")
		*o = Origin{Kind: OriginDeclared, Layer: parts[0]}

		if parts = parts[1:]; len(parts) > 0 && parts[len(parts)-1] == "frontmatter" {
			o.Frontmatter, parts = true, parts[:len(parts)-1]
		}

		o.Detail = strings.Join(parts, ", ")
	case strings.HasPrefix(s, "derived from project name "):
		*o = DerivedFrom(strings.TrimPrefix(s, "derived from project name "))
	default:
		*o = OriginOf(OriginKind(s))
	}

	return nil
}

// TrackerKind is the tracker a project's tasks live in, as the frontmatter
// names it; String gives the name the rest of f10 shows.
type TrackerKind string

// The trackers f10 knows.
const (
	TrackerGitHub TrackerKind = "github"
	TrackerGitLab TrackerKind = "gitlab"
	TrackerNotion TrackerKind = "notion"
	TrackerJira   TrackerKind = "jira"
	TrackerFiles  TrackerKind = "files"
)

// TrackerKinds lists the kinds in the order the vocabulary shows them.
var TrackerKinds = []TrackerKind{TrackerGitHub, TrackerGitLab, TrackerNotion, TrackerJira, TrackerFiles}

var trackerNames = map[TrackerKind]string{
	TrackerGitHub: "GitHub Issues",
	TrackerGitLab: "GitLab work items",
	TrackerNotion: "Notion",
	TrackerJira:   "Jira",
	TrackerFiles:  "local files",
}

func (k TrackerKind) String() string { return trackerNames[k] }

// Site is the tracker as a sentence names it ("Search GitHub too").
func (k TrackerKind) Site() string {
	switch k {
	case TrackerGitHub:
		return "GitHub"
	case TrackerGitLab:
		return "GitLab"
	case TrackerFiles:
		return "the task files"
	case TrackerNotion, TrackerJira:
		return k.String()
	default:
		return ""
	}
}

// HostIssues says the tasks are the code host's own issues, which the host
// CLI reads without a driver.
func (k TrackerKind) HostIssues() bool { return k == TrackerGitHub || k == TrackerGitLab }

// MarshalText keeps the JSON the shown name, as config and standup print it.
func (k TrackerKind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// UnmarshalText reads the shown name back, or the frontmatter word.
func (k *TrackerKind) UnmarshalText(text []byte) error {
	for kind, name := range trackerNames {
		if string(text) == name || string(text) == string(kind) {
			*k = kind

			return nil
		}
	}

	if len(text) > 0 {
		return fmt.Errorf("%q is not a tracker kind", text)
	}

	*k = ""

	return nil
}

// StaleAfter is the age past which a task is judged before it is planned,
// kept with the word that declared it, since the stale mark quotes the
// user's `14d` back rather than an equal `2w`. The zero value is off.
type StaleAfter struct {
	Duration time.Duration
	declared string
}

// NewStaleAfter reads a stale_after value, `10d` or `3w`.
func NewStaleAfter(value string) (StaleAfter, error) {
	d, err := ParseStaleAfter(value)
	if err != nil {
		return StaleAfter{}, err
	}

	return StaleAfter{Duration: d, declared: value}, nil
}

// On says a stale_after is in force.
func (s StaleAfter) On() bool { return s.Duration > 0 }

// Stale reports a task created at that time is older than the value, at now.
// It is the one age comparison, so task read's mark and the readiness check
// never disagree. An undeclared value, or a task with no date, is never stale.
func (s StaleAfter) Stale(created, now time.Time) bool {
	return s.On() && !created.IsZero() && now.Sub(created) > s.Duration
}

// String is the value as declared; "" when off.
func (s StaleAfter) String() string { return s.declared }

// MarshalText keeps the JSON the declared form.
func (s StaleAfter) MarshalText() ([]byte, error) { return []byte(s.declared), nil }

// UnmarshalText reads the declared form.
func (s *StaleAfter) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*s = StaleAfter{}

		return nil
	}

	v, err := NewStaleAfter(string(text))
	*s = v

	return err
}
