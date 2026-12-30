package auditreport

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// taskLine is one line of `## Tasks`: a task, then the findings it holds.
var taskLine = regexp.MustCompile(`^- ([^\s:,]+): (.+)$`)

// tie puts each task of the Tasks section on the findings it names.
func (r *Report) tie() {
	for _, s := range r.Sections {
		if !strings.EqualFold(s.Title, tasksTitle) || len(s.Blocks) == 0 {
			continue
		}

		for l := range strings.Lines(s.Blocks[0].Text) {
			m := taskLine.FindStringSubmatch(strings.TrimSpace(l))
			if m == nil {
				continue
			}

			for ref := range strings.SplitSeq(m[2], ",") {
				if f, err := r.Find(strings.TrimSpace(ref)); err == nil && !slices.Contains(f.Tasks, m[1]) {
					f.Tasks = append(f.Tasks, m[1])
				}
			}
		}
	}
}

// Find is the one finding ref names, by a bug's number or a reviewer's id.
func (r *Report) Find(ref string) (*Finding, error) {
	var found []*Finding

	for i := range r.Sections {
		for _, f := range r.Sections[i].findings() {
			if !strings.EqualFold(f.Number, ref) && !slices.ContainsFunc(f.IDs, func(id string) bool {
				return strings.EqualFold(id, ref)
			}) {
				continue
			}

			if f.Same != nil {
				f = f.Same
			}

			if !slices.Contains(found, f) {
				found = append(found, f)
			}
		}
	}

	switch len(found) {
	case 0:
		return nil, fmt.Errorf("the report has no finding %s", ref)
	case 1:
		return found[0], nil
	}

	names := make([]string, len(found))
	for i, f := range found {
		names[i] = f.Name() + " (" + f.Title + ")"
	}

	return nil, fmt.Errorf("%s names %d findings: %s", ref, len(found), strings.Join(names, "; "))
}

// Link is text with task tied to the findings refs name, in a Tasks section
// at its end. A tie it already has is left as it is.
func Link(text, task string, refs []string) (string, error) {
	if strings.ContainsAny(task, " \t\n:,") || task == "" {
		return "", fmt.Errorf("%q is not a task id", task)
	}

	r := Parse(text)

	var add []string

	for _, ref := range refs {
		f, err := r.Find(ref)
		if err != nil {
			return "", err
		}

		if !slices.Contains(f.Tasks, task) {
			f.Tasks = append(f.Tasks, task)
			add = append(add, ref)
		}
	}

	if len(add) == 0 {
		return text, nil
	}

	entry := "- " + task + ": " + strings.Join(add, ", ") + "\n"

	if n := len(r.Sections); n > 0 && strings.EqualFold(r.Sections[n-1].Title, tasksTitle) {
		return ended(text) + entry, nil
	}

	return ended(text) + "\n## Tasks\n\n" + entry, nil
}

func ended(text string) string {
	if text == "" || strings.HasSuffix(text, "\n") {
		return text
	}

	return text + "\n"
}
