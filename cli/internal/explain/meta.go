package explain

import (
	"strconv"
	"strings"
	"time"
)

// The two ways an explain is delivered.
const (
	ModePlain = "plain"
	ModePaced = "paced"
)

// RefNone is Meta.BranchRef for a branch this clone had no ref of when the
// explain was written, such as a fork's. It keeps "gone" for one that was here.
const RefNone = "none"

// Meta is the `key: value` header a saved explain opens with. A record from
// before the header existed has none, which is how the two are told apart.
type Meta struct {
	Subject     string
	Asked       string // the words that framed the question
	Task        string
	Paths       []string // what the subject is made of, from the repository's root
	Branch      string
	BranchRef   string
	Commit      string
	Uncommitted bool // written over work no commit holds
	Written     time.Time
	Session     string
	Agent       string // the agent host's id for the pane the asking agent ran in
	Mode        string
	// Read is how many beats a paced reader saw, and Total how many there were.
	// Both are 0 for a plain explain and for a read whose end nobody saw
	Read, Total int
	// About is what the daemon explained, as `task FT-12` or `path a/b`, and
	// Given a hash of what the run was handed. Both are empty for an explain
	// written in a session
	About string
	Given string
}

// Render is the header's lines, one per value set. A value is folded to one
// line, since a newline in it would end the header or forge a key.
func (m Meta) Render() string {
	var b strings.Builder

	add := func(key, value string) {
		if value = strings.Join(strings.Fields(value), " "); value != "" {
			b.WriteString(key + ": " + value + "\n")
		}
	}

	add("subject", m.Subject)
	add("asked", m.Asked)
	add("task", m.Task)

	for _, p := range m.Paths {
		add("path", p)
	}

	add("branch", m.Branch)
	add("branch ref", m.BranchRef)
	add("commit", m.Commit)

	if m.Uncommitted {
		add("uncommitted", "yes")
	}

	if !m.Written.IsZero() {
		add("written", m.Written.UTC().Format(time.RFC3339))
	}

	add("session", m.Session)
	add("agent", m.Agent)
	add("mode", m.Mode)

	if m.Total > 0 {
		add("read", strconv.Itoa(m.Read)+" of "+strconv.Itoa(m.Total))
	}

	add("about", m.About)
	add("given", m.Given)

	return b.String()
}

// ParseMeta splits a saved explain into its header and the rest. It reports
// false, and the rest is the whole text, for a text that opens with anything but a header.
func ParseMeta(text string) (Meta, string, bool) {
	var m Meta

	if !strings.HasPrefix(text, "subject: ") {
		return Meta{}, text, false
	}

	rest := text

	for rest != "" {
		line, after, _ := strings.Cut(rest, "\n")
		rest = after

		if strings.TrimSpace(line) == "" {
			break
		}

		key, value, _ := strings.Cut(line, ":")
		setMeta(&m, key, strings.TrimSpace(value))
	}

	return m, rest, true
}

// setMeta reads one header line. A key it does not know is a later version's.
func setMeta(m *Meta, key, value string) {
	switch key {
	case "subject":
		m.Subject = value
	case "asked":
		m.Asked = value
	case "task":
		m.Task = value
	case "path":
		m.Paths = append(m.Paths, value)
	case "branch":
		m.Branch = value
	case "branch ref":
		m.BranchRef = value
	case "commit":
		m.Commit = value
	case "uncommitted":
		m.Uncommitted = value == "yes"
	case "written":
		m.Written, _ = time.Parse(time.RFC3339, value)
	case "session":
		m.Session = value
	case "agent":
		m.Agent = value
	case "mode":
		m.Mode = value
	case "read":
		read, total, _ := strings.Cut(value, " of ")
		m.Read, _ = strconv.Atoi(read)
		m.Total, _ = strconv.Atoi(total)
	case "about":
		m.About = value
	case "given":
		m.Given = value
	}
}
