// Package findings reads a review's findings file in the shape
// steps/review.md fixes: a `key: value` header, a categories list, and a
// block per finding with the verdict and reason resolve appends.
package findings

import (
	"bufio"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/taskid"
)

// File is one findings file.
type File struct {
	Task       string
	Round      string
	Reviewed   string // the sha, plus ` dirty` when the tree differed
	Snapshot   string // the commit keeping a dirty round's tree, empty for none
	PR         int    // the PR reviewed, written #204 or !204; 0 for none or a file older than the line
	Reviewer   string // `local`, a remote identity, or both: `local, claude[bot]`
	Verdict    string // clean or findings
	Depth      string // light on a light round, else empty
	Reviewers  string // `2` on a paired round, `1 of 2` when one of the pair failed, else empty
	Categories map[string]int
	NotShown   map[string]int // the findings the reviewer cut, by severity
	Rules      []Rule
	BadRules   []string // the lines of ## Task rules that are in no rule's shape
	Findings   []Finding
}

// Rule is one line of `## Task rules`: a rule the task sets, and whether
// the reviewer broke it.
type Rule struct {
	Text  string // the rule, in the task's words
	State string // broken, held or not settled
	Note  string // the finding's id, what was tried, or why it is not settled
}

// Finding is one block. Prior-round blocks carry their round-one id and the
// status the second review gave them.
type Finding struct {
	ID       string
	Title    string
	Category string
	Severity string // one of Severities, or empty in older files and remote reviews
	Prior    bool
	Status   string // prior round only: fixed, still open, ...
	Source   string // local or remote, in a file both halves wrote; empty: the header's reviewer
	Verdict  string // as written, attachments included: `skip +reply`
	Reason   string
	Where    string // `path/to/file.go:123`, as written
	From     []Part // paired round only: the part blocks the merge made this one from
}

// Part names one block of one reviewer's part file on a paired round.
type Part struct {
	Letter string // a or b
	ID     string
}

var (
	heading     = regexp.MustCompile(`^###\s+(\d+\.\d+)\s+(.*)$`)
	priorStatus = regexp.MustCompile(
		`\s+-\s+(fixed|still open|fix introduced a problem|explanation accepted|explanation disputed)$`,
	)
	countLine = regexp.MustCompile(`^-\s+(.+?):\s+(.+)$`)
	// the state is a prefix, since a reviewer may qualify it: `held for the status: ...`
	ruleLine     = regexp.MustCompile(`^-\s+"(.+)"\s+-\s+(?i)(broken|held|not settled)\b[\s:,]*(.*)$`)
	notShownPart = regexp.MustCompile(`(\d+)\s+(blocker|major|minor|nit)\b`)
	fromPart     = regexp.MustCompile(`\b([ab])\s+(\d+\.\d+)\b`)
)

// Severities are a finding's four levels, worst first.
var Severities = []string{"blocker", "major", "minor", "nit"}

// ErrNoHeader is a file without the header's task and round.
var ErrNoHeader = errors.New("findings: no header")

// Parse reads a findings file's text.
func Parse(text string) (*File, error) {
	f := &File{Categories: map[string]int{}}
	section := "header"

	var cur *Finding

	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t")

		if name, ok := strings.CutPrefix(line, "## "); ok {
			section = strings.ToLower(strings.TrimSpace(name))
			cur = nil

			continue
		}

		switch section {
		case "header":
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}

			value = strings.TrimSpace(value)

			switch strings.TrimSpace(key) {
			case "task":
				f.Task = value
			case "round":
				f.Round = value
			case "reviewed":
				f.Reviewed = value
			case "snapshot":
				f.Snapshot = value
			case "pr":
				f.PR = taskid.RequestNumber(value)
			case "reviewer":
				f.Reviewer = value
			case "verdict":
				f.Verdict = value
			case "depth":
				f.Depth = value
			case "reviewers":
				f.Reviewers = value
			}
		case "task rules":
			if m := ruleLine.FindStringSubmatch(line); m != nil {
				f.Rules = append(f.Rules, Rule{Text: m[1], State: strings.ToLower(m[2]), Note: m[3]})
			} else if strings.HasPrefix(line, "- ") {
				f.BadRules = append(f.BadRules, line)
			}
		case "categories":
			if rest, ok := strings.CutPrefix(line, "Not shown:"); ok {
				f.NotShown = map[string]int{}

				for _, m := range notShownPart.FindAllStringSubmatch(rest, -1) {
					n, _ := strconv.Atoi(m[1])
					f.NotShown[m[2]] = n
				}

				continue
			}

			if m := countLine.FindStringSubmatch(line); m != nil {
				n, err := strconv.Atoi(strings.TrimSpace(m[2]))
				if err != nil {
					n = 0 // `none found`
				}

				f.Categories[m[1]] = n
			}
		case "prior round", "findings":
			if m := heading.FindStringSubmatch(line); m != nil {
				f.Findings = append(f.Findings, Finding{ID: m[1], Title: m[2], Prior: section == "prior round"})
				cur = &f.Findings[len(f.Findings)-1]

				if cur.Prior {
					if s := priorStatus.FindStringSubmatch(cur.Title); s != nil {
						cur.Status = s[1]
						cur.Title = strings.TrimSuffix(cur.Title, s[0])
					}
				}

				continue
			}

			if cur == nil {
				continue
			}

			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}

			value = strings.TrimSpace(value)

			switch key {
			case "category":
				cur.Category = value
			case "severity":
				cur.Severity = strings.ToLower(value)
			case "source":
				cur.Source = strings.ToLower(value)
			case "verdict":
				cur.Verdict = value
			case "reason":
				cur.Reason = value
			case "where":
				cur.Where = value
			case "from":
				for _, m := range fromPart.FindAllStringSubmatch(value, -1) {
					cur.From = append(cur.From, Part{Letter: m[1], ID: m[2]})
				}
			}
		}
	}

	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("findings: %w", err)
	}

	if f.Task == "" || f.Round == "" {
		return f, ErrNoHeader
	}

	return f, nil
}

// Location splits Where into its path and line; ok is false when it names
// no line.
func (fd Finding) Location() (string, int, bool) {
	path, rest, ok := strings.Cut(strings.Trim(fd.Where, "` "), ":")
	if !ok || path == "" {
		return "", 0, false
	}

	digits := rest
	if i := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		digits = rest[:i]
	}

	line, err := strconv.Atoi(digits)

	return path, line, err == nil && line > 0
}

// Halves is which reviewers the header names: `local`, a remote identity,
// or both, comma-separated.
func (f *File) Halves() (bool, bool) {
	var local, remote bool

	for name := range strings.SplitSeq(f.Reviewer, ",") {
		switch name = strings.TrimSpace(name); name {
		case "":
		case "local":
			local = true
		default:
			remote = true
		}
	}

	return local, remote
}

// Remote reports whether the remote half raised a finding: its own
// `source:` line, else the header, a file naming both halves reading an
// untagged block as local.
func (f *File) Remote(fd Finding) bool {
	if fd.Source != "" {
		return fd.Source == "remote"
	}

	local, remote := f.Halves()

	return remote && !local
}

// Reopens reports whether a prior finding's status awaits a verdict.
func Reopens(status string) bool {
	switch status {
	case "still open", "fix introduced a problem", "explanation disputed":
		return true
	default:
		return false
	}
}
