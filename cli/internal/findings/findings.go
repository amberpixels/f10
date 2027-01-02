// Package findings reads a review's findings file in the shape
// steps/review.md fixes: a `key: value` header, a categories list, and a
// block per finding with the lines resolve appends.
package findings

import (
	"bufio"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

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
	Sections   []Section
	Findings   []Finding
}

// Section is a section Parse has no fields of its own for, as written.
type Section struct {
	Title string
	Text  string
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

	Summary    string
	Failure    string
	Confidence string // confirmed or plausible
	Lore       string
	Body       string // the reviewer's text, without the proposed fix
	Fix        string // what the reviewer proposed, from `Fix:` on

	Changed  string // what a fix changed
	Question string // what an ask asked, kept once it is answered
	Answer   string
	Commit   string // the commit that holds the fix, which the commit command records
	Waiting  bool   // the fix was left in the working tree, for a later commit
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
	// a proposed fix opens a line or a sentence
	proposed = regexp.MustCompile("(?:^|\n|[.!?)\"`]\\s+)(Fix:\\s*)")
)

// Severities are a finding's four levels, worst first.
var Severities = []string{"blocker", "major", "minor", "nit"}

// ErrNoHeader is a file without the header's task and round.
var ErrNoHeader = errors.New("findings: no header")

// Parse reads a findings file's text.
func Parse(text string) (*File, error) {
	f := &File{Categories: map[string]int{}}
	section := "header"

	var (
		cur  *Finding
		body []string
		more *string // the value of resolve's that a line with no key continues
	)

	// a block ends at the next heading, the next section or the end
	end := func() {
		if cur != nil {
			setBody(cur, strings.Join(body, "\n"))
		}

		cur, body, more = nil, nil, nil
	}

	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t")

		if name, ok := strings.CutPrefix(line, "## "); ok {
			end()

			name = strings.TrimSpace(name)
			section = strings.ToLower(name)

			switch section {
			case "task rules", "prior round", "findings":
			default:
				f.Sections = append(f.Sections, Section{Title: name})
			}

			continue
		}

		if n := len(f.Sections); n > 0 && strings.EqualFold(f.Sections[n-1].Title, section) {
			f.Sections[n-1].Text += line + "\n"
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
				end()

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

			if readLine(cur, line, &more) {
				continue
			}

			if cur.Verdict == "" {
				body = append(body, line)
			} else if more != nil {
				*more = strings.TrimSpace(*more + "\n" + line)
			}
		}
	}

	end()

	for i := range f.Sections {
		f.Sections[i].Text = strings.TrimSpace(f.Sections[i].Text)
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

// Paths is every file Where names, each once. A line may name several, as
// `a.go:12-20, b.go:4`.
func (fd Finding) Paths() []string {
	var out []string

	for _, word := range strings.FieldsFunc(fd.Where, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",;`", r)
	}) {
		path, line, ok := strings.Cut(unwrap(word), ":")
		path = strings.TrimRight(path, ".")

		// a word is a path when it has a line, a folder or an extension
		if !ok || line == "" || !unicode.IsDigit(rune(line[0])) {
			if !strings.ContainsAny(path, "/.") {
				continue
			}
		}

		if path != "" && strings.Trim(path, "0123456789-") != "" && !slices.Contains(out, path) {
			out = append(out, path)
		}
	}

	return out
}

// unwrap drops the parentheses around a word and keeps a path's own, as in
// `app/(auth)/page.tsx`.
func unwrap(word string) string {
	if strings.HasPrefix(word, "(") && strings.HasSuffix(word, ")") {
		return word[1 : len(word)-1]
	}

	switch opened, closed := strings.Count(word, "("), strings.Count(word, ")"); {
	case opened > closed:
		return strings.TrimPrefix(word, "(")
	case closed > opened:
		return strings.TrimSuffix(word, ")")
	}

	return word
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

// Settled is how the finding stands in a word: open, fix, skip or ask, and
// "" for a verdict outside these. A person may write more than the word, or
// its past form. A finding with no verdict goes by what a later round said.
func (fd Finding) Settled() string {
	word := strings.ToLower(strings.TrimSpace(fd.Verdict))
	if end := strings.IndexFunc(word, func(r rune) bool { return !unicode.IsLetter(r) }); end >= 0 {
		word = word[:end]
	}

	switch word {
	case "fix", "fixed":
		return "fix"
	case "skip", "skipped":
		return "skip"
	case "ask":
		return "ask"
	case "":
		switch fd.Status {
		case "fixed":
			return "fix"
		case "explanation accepted":
			return "skip"
		}

		return "open"
	}

	return ""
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

// readLine reads a block's line that opens with a key it knows, and points more
// at the value the next lines go on with. The keys only resolve writes count
// after the verdict, so a reviewer's sentence may open with one.
func readLine(fd *Finding, line string, more **string) bool {
	key, value, ok := strings.Cut(line, ":")
	if !ok {
		return false
	}

	value = strings.TrimSpace(value)

	switch key {
	case "category":
		fd.Category = value
	case "severity":
		fd.Severity = strings.ToLower(value)
	case "source":
		fd.Source = strings.ToLower(value)
	case "where":
		fd.Where = value
	case "from":
		for _, m := range fromPart.FindAllStringSubmatch(value, -1) {
			fd.From = append(fd.From, Part{Letter: m[1], ID: m[2]})
		}
	case "lore":
		fd.Lore = value
	case "verdict":
		fd.Verdict = value
		*more = &fd.Reason

		return true
	case "reason":
		fd.Reason = value
		*more = &fd.Reason

		return true
	default:
		if fd.Verdict == "" {
			return readReviewed(fd, key, value)
		}

		return readSettled(fd, key, value, more)
	}

	*more = nil

	return true
}

// readReviewed reads the reviewer's one-line fields, each once: a later line
// that opens the same way is text.
func readReviewed(fd *Finding, key, value string) bool {
	to := map[string]*string{"summary": &fd.Summary, "failure": &fd.Failure, "confidence": &fd.Confidence}[key]
	if to == nil || *to != "" {
		return false
	}

	*to = value

	return true
}

func readSettled(fd *Finding, key, value string, more **string) bool {
	if key == commitKey {
		*more = nil

		if fd.Waiting = value == waiting; !fd.Waiting {
			fd.Commit = value
		}

		return true
	}

	to := map[string]*string{"changed": &fd.Changed, "question": &fd.Question, "answer": &fd.Answer}[key]
	if to == nil {
		return false
	}

	*to, *more = value, to

	return true
}

// setBody splits the proposed fix off the reviewer's text. A text with no
// `Fix:` stays whole.
func setBody(fd *Finding, text string) {
	fd.Body = strings.TrimSpace(text)

	if m := proposed.FindStringSubmatchIndex(fd.Body); m != nil {
		fd.Body, fd.Fix = strings.TrimSpace(fd.Body[:m[2]]), strings.TrimSpace(fd.Body[m[3]:])
	}
}
