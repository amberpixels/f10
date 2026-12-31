package facts

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// builtinKindLabels are the labels a new task of each kind gets when
// tracker.kinds leaves the kind out.
var builtinKindLabels = map[string][]string{"bug": {"bug"}, "refactor": {"refactor"}, "spike": {"spike"}}

// builtinReadLabels name a kind when a task is read, so a task labelled on
// the tracker by hand still plans as its kind.
var builtinReadLabels = map[string]string{
	"bug": "bug", "defect": "bug", "regression": "bug",
	"refactor": "refactor", "tech-debt": "refactor",
	"spike": "spike", "research": "spike", "investigation": "spike",
}

// AssigneeMe is tracker.create's assignee for whoever creates the task.
const AssigneeMe = "me"

// CreateDecl is tracker.create: what every task f10 creates carries.
type CreateDecl struct {
	Status   string `yaml:"status,omitempty"`
	Labels   Labels `yaml:"labels,omitempty"`
	Assignee string `yaml:"assignee,omitempty"` // AssigneeMe, or a name as the tracker knows it
}

// IsZero reports nothing declared, for omitempty and the layer merge.
func (c CreateDecl) IsZero() bool { return c.Status == "" && c.Labels == nil && c.Assignee == "" }

const assigneeKey = "tracker.create.assignee: "

// checkCreate refuses an assignee that is wrong on every tracker.
func (t TrackerDecl) checkCreate() []string {
	who := strings.TrimSpace(t.Create.Assignee)

	switch {
	case strings.EqualFold(who, "@"+AssigneeMe):
		return []string{assigneeKey + "write `me` for whoever creates the task, not " + strconv.Quote(who)}
	case strings.HasPrefix(who, "@"):
		return []string{assigneeKey + "write the name without its @: " + strings.TrimPrefix(who, "@")}
	case strings.ContainsAny(who, "\r\n"):
		return []string{assigneeKey + "one name, on one line"}
	}

	return nil
}

// checkLogin refuses an assignee gh or glab would read as something else.
// Both split the flag at commas, and glab reads a leading sign as a person
// to add or remove. It runs on the resolved kind, which project.md may
// leave out.
func (e *Effective) checkLogin() {
	who := e.CreateAssignee
	if who == "" || strings.HasPrefix(who, "@") || strings.ContainsAny(who, "\r\n") {
		return // nothing to check, or checkCreate reports it
	}

	if strings.ContainsAny(who, ", \t") || strings.ContainsAny(who[:1], "!+-") {
		e.problem(true, "project.md frontmatter: %s%q is not one login: write `me` or a login such as octocat",
			assigneeKey, who)
	}
}

// checkKinds refuses a kind outside TaskKinds and a label two kinds share,
// since reading it back could not tell them apart.
func (t TrackerDecl) checkKinds() []string {
	var bad []string

	seen := map[string]string{}

	for _, kind := range slices.Sorted(maps.Keys(t.Kinds)) {
		if !slices.Contains(TaskKinds, kind) {
			bad = append(bad, fmt.Sprintf("tracker.kinds: %q is not one of %s", kind, strings.Join(TaskKinds, ", ")))

			continue
		}

		for _, name := range t.Kinds[kind] {
			key := strings.ToLower(name)
			if other, dup := seen[key]; dup && other != kind {
				bad = append(
					bad,
					fmt.Sprintf("tracker.kinds: label %q is listed under both %s and %s", name, other, kind),
				)

				continue
			}

			seen[key] = kind
		}
	}

	return bad
}

// KindLabels are the labels a new task of kind gets: tracker.kinds' list
// when it names the kind (declared), else the built-in one. An unknown kind
// is an error.
func (e *Effective) KindLabels(kind string) ([]string, bool, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if !slices.Contains(TaskKinds, kind) {
		return nil, false, fmt.Errorf("kind %q is not one of %s", kind, strings.Join(TaskKinds, ", "))
	}

	if labels, ok := e.TrackerKinds[kind]; ok {
		return labels, true, nil
	}

	return builtinKindLabels[kind], false, nil
}

// KindOf is the kind a task names, "" for none. A label tracker.kinds lists
// comes first, since the project's own filing wins. Then comes its issue
// type when that names a kind, case ignored, then the built-in read labels.
// A tracker without issue types passes "".
func (e *Effective) KindOf(issueType string, labels []string) string {
	for _, l := range labels {
		key := strings.ToLower(strings.TrimSpace(l))

		for _, kind := range TaskKinds {
			if slices.ContainsFunc(e.TrackerKinds[kind], func(x string) bool { return strings.EqualFold(x, key) }) {
				return kind
			}
		}
	}

	if kind := strings.ToLower(strings.TrimSpace(issueType)); slices.Contains(TaskKinds, kind) {
		return kind
	}

	for _, l := range labels {
		if kind, ok := builtinReadLabels[strings.ToLower(strings.TrimSpace(l))]; ok {
			return kind
		}
	}

	return ""
}

// BuiltinKindOf is KindOf for a project whose facts are not at hand.
func BuiltinKindOf(issueType string, labels []string) string {
	return (&Effective{}).KindOf(issueType, labels)
}
