package hostops

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amberpixels/f10/cli/internal/mdline"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// A Property is one named value a tracker keeps on a task.
type Property struct{ Name, Value string }

// A Header is what a task's doc says before its text.
type Header struct {
	State   string
	URL     string
	Labels  []string
	Created time.Time
	// Status is the tracker's own status where State is only open or closed
	Status string
	// Priority is the tracker's own word, "" for none stated. A driver's is
	// among Properties too
	Priority string
	// Size is one of trackerdriver.Sizes, "" for none stated
	Size string
	// Properties are the tracker's other fields, in its order. A driver's
	// Status is State and is not among them.
	Properties []Property
	// Text is the doc without its title and its header.
	Text string
}

// The names of the header's items that say a status and a priority.
const (
	statusKey   = "status"
	priorityKey = "priority"
)

// PriorityShown is the header item naming a priority, "" for none.
func PriorityShown(priority string) string {
	if priority == "" {
		return ""
	}

	return priorityKey + ": " + priority
}

// maxPropertyName is the longest name of a property, in characters. A longer
// start of a line is a sentence with a colon in it.
const maxPropertyName = 40

// ReadHeader splits a task's doc into its header and its text. driver says
// that a tracker driver may have written it: only such a doc names a property
// per line. IssueDoc writes a host's whole header, so there a line like
// `Browser: Safari` is the issue's own text.
func ReadHeader(doc string, driver bool) Header {
	var h Header

	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	at := 0
	skip := func() {
		for at < len(lines) && strings.TrimSpace(lines[at]) == "" {
			at++
		}
	}

	skip()

	if at < len(lines) && strings.HasPrefix(lines[at], "# ") {
		at++
	}

	skip()

	if at < len(lines) && bareAddress(lines[at]) {
		h.URL = strings.TrimSpace(lines[at])
		at++
	}

	skip()

	if at < len(lines) && h.status(lines[at], driver) {
		at++
	}

	skip()

	if at < len(lines) && strings.HasPrefix(lines[at], "fields · ") {
		h.fields(lines[at])

		at++
	}

	skip()

	if driver {
		at += h.block(lines[at:])
	}

	for _, p := range h.Properties {
		if h.Priority == "" && strings.EqualFold(p.Name, priorityKey) {
			h.Priority = p.Value
		}
	}

	h.Text = strings.Trim(strings.Join(lines[at:], "\n"), "\n")

	return h
}

func bareAddress(line string) bool {
	line = strings.TrimSpace(line)

	return strings.Contains(line, "://") && !strings.ContainsAny(line, " \t")
}

// status reads the line of facts joined by ` · `. It is one only with a date,
// a kind or an address on it, since a sentence may hold the dot too. A host's
// has the labels after the state. A driver may add any item of its own, and
// one with no name is under Other.
func (h *Header) status(line string, driver bool) bool {
	var (
		got   Header
		known bool
		words []string
	)

	for item := range strings.SplitSeq(line, " · ") {
		item = strings.TrimSpace(item)
		name, value, _ := strings.Cut(item, ": ")

		switch {
		case strings.HasPrefix(item, "created "):
			date, _, _ := strings.Cut(strings.TrimPrefix(item, "created "), " ")
			if at, err := time.Parse(time.DateOnly, date); err == nil {
				got.Created, known = at, true
			}
		case bareAddress(item):
			got.URL, known = item, true
		case name == sizeKey && trackerdriver.SizeWord(value) != "":
			got.Size, known = trackerdriver.SizeWord(value), true
		case name == statusKey && value != "":
			got.Status, known = value, true
		case !driver && name == priorityKey && value != "":
			got.Priority, known = value, true
		case name == "kind" || name == "milestone":
			got.Properties = append(got.Properties, Property{strings.ToUpper(name[:1]) + name[1:], value})
			known = true
		case driver && name != "" && value != "":
			got.Properties = append(got.Properties, Property{name, value})
		default:
			words = append(words, item)
		}
	}

	if !known || !driver && len(words) > 2 {
		return false
	}

	// the state is first, then the labels
	if len(words) > 0 {
		h.State = words[0]
	}

	switch {
	case len(words) < 2:
	case driver:
		got.Properties = append(got.Properties, Property{"Other", strings.Join(words[1:], ", ")})
	default:
		h.Labels = strings.Split(words[1], ", ")
	}

	if got.URL != "" {
		h.URL = got.URL
	}

	h.Created, h.Properties, h.Size = got.Created, got.Properties, got.Size
	h.Status, h.Priority = got.Status, got.Priority

	return true
}

// fields reads the line fieldsLine writes.
func (h *Header) fields(line string) {
	for item := range strings.SplitSeq(strings.TrimPrefix(line, "fields · "), " · ") {
		if name, value, ok := strings.Cut(item, ": "); ok {
			h.Properties = append(h.Properties, Property{name, value})
		} else if n := len(h.Properties); n > 0 {
			// the value holds the dot itself
			h.Properties[n-1].Value += " · " + item
		}
	}
}

// block reads a driver's properties, one per line, up to the first line that
// is none, and returns how many lines they took. A single one is a sentence
// of the text, unless it is the status.
func (h *Header) block(lines []string) int {
	var got []Property

	for _, line := range lines {
		name, value, ok := mdline.Cut(line, ":")
		if !ok || value == "" || name == "" || utf8.RuneCountInString(name) > maxPropertyName ||
			strings.HasPrefix(line, " ") || strings.HasPrefix(value, "//") || AfterID(line) != "" {
			break
		}

		if _, item := mdline.Item(line); item || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ">") {
			break
		}

		got = append(got, Property{name, value})
	}

	if len(got) == 0 || len(got) == 1 && !strings.EqualFold(got[0].Name, "status") {
		return 0
	}

	for _, p := range got {
		switch {
		case strings.EqualFold(p.Name, "status") && h.State == "":
			h.State = p.Value
		case strings.EqualFold(p.Name, "labels") && len(h.Labels) == 0:
			h.Labels = strings.Split(p.Value, ", ")
		case strings.EqualFold(p.Name, sizeKey) && h.Size == "" && trackerdriver.SizeWord(p.Value) != "":
			h.Size = trackerdriver.SizeWord(p.Value)
		default:
			h.Properties = append(h.Properties, p)
		}
	}

	return len(got)
}
