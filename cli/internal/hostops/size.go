package hostops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// sizeKey names the size on a task's line of facts.
const sizeKey = "size"

// SizeShown is the header item naming a task's size, "" for none.
func SizeShown(size string) string {
	if size == "" {
		return ""
	}

	return sizeKey + ": " + size
}

// SizeOf is the biggest size the issue's labels carry, "" for none.
func (h Host) SizeOf(labels []string) string {
	best := -1
	for _, name := range labels {
		if rank, ok := trackerdriver.SizeRank(h.Sizes[strings.ToLower(name)]); ok {
			best = max(best, rank)
		}
	}

	if best < 0 {
		return ""
	}

	return trackerdriver.Sizes[best]
}

// otherLabels is labels without the ones that carry a size, which a task's
// doc states as an item of its own.
func (h Host) otherLabels(labels []string) []string {
	return slices.DeleteFunc(slices.Clone(labels), func(l string) bool { return h.Sizes[strings.ToLower(l)] != "" })
}

// SetSize puts the label of size on the issue and takes the other sizes' off.
// It is a write of its own, because gh refuses a whole edit over one label
// the repository lacks. A label f10 chose is created when it is missing. One
// the project named is not, since that is more likely a typo.
func (h Host) SetSize(ctx context.Context, number, size string) error {
	if len(h.Sizes) == 0 {
		return errors.New("tracker.size in project.md keeps sizes off " + h.Name)
	}

	label := PriorityLabel(size, h.Sizes)
	if label == "" {
		return fmt.Errorf("tracker.size in project.md maps no label to %s", size)
	}

	iss, err := h.Issue(ctx, number)
	if err != nil {
		return err
	}

	edit := forge.IssueEdit{AddLabels: []string{label}}

	for _, name := range iss.Labels {
		switch h.Sizes[strings.ToLower(name)] {
		case "":
		case size:
			edit.AddLabels = nil
		default:
			edit.RemoveLabels = append(edit.RemoveLabels, name)
		}
	}

	err = h.EditIssue(ctx, number, edit)
	if err == nil || h.OwnSizes || len(edit.AddLabels) == 0 || h.GitLab() {
		return err
	}

	// gh says a missing label in several ways, so creating it is the test
	if h.CreateLabel(ctx, label, "How big the task is, not how long it takes") != nil {
		return err
	}

	return h.EditIssue(ctx, number, edit)
}

// SettleSizes spells each row's size as the contract does, and drops a word
// outside it with one warning per word, as SettlePriorities does.
func SettleSizes(rows []Row, warn io.Writer) []Row {
	var unknown []string

	for i, r := range rows {
		rows[i].Size = trackerdriver.SizeWord(r.Size)
		if r.Size != "" && rows[i].Size == "" && !slices.Contains(unknown, r.Size) {
			unknown = append(unknown, r.Size)
		}
	}

	for _, v := range unknown {
		ui.Warnf(warn, "size %q is not one of %s; ignored", v, strings.Join(trackerdriver.Sizes, ", "))
	}

	return rows
}

// WithSize is a task's doc with size on its line of facts, in place of the
// one there. A doc with no such line gets one under its heading and url.
func WithSize(doc, size string, driver bool) string {
	if size == "" || ReadHeader(doc, driver).Size == size {
		return doc
	}

	lines := strings.Split(doc, "\n")
	at := 0

	skip := func(is func(string) bool) {
		for at < len(lines) && strings.TrimSpace(lines[at]) == "" {
			at++
		}

		if at < len(lines) && is(lines[at]) {
			at++
		}
	}

	skip(func(l string) bool { return strings.HasPrefix(l, "# ") })
	skip(bareAddress)
	skip(func(string) bool { return false })

	if at < len(lines) && new(Header).status(strings.TrimRight(lines[at], "\r"), driver) {
		items := strings.Split(strings.TrimRight(lines[at], "\r"), " · ")
		items = slices.DeleteFunc(items, func(s string) bool {
			word, ok := strings.CutPrefix(strings.TrimSpace(s), sizeKey+": ")

			return ok && trackerdriver.SizeWord(word) != ""
		})
		lines[at] = strings.Join(append(items, SizeShown(size)), " · ")

		return strings.Join(lines, "\n")
	}

	return strings.Join(slices.Insert(lines, at, SizeShown(size), ""), "\n")
}
