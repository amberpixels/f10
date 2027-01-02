// Package auditreport reads an audit report into its sections and findings.
// The step fixes one shape for a finding, but older reports mix several, so
// each block is matched on its own. One it does not understand stays text in
// its place. The blocks always join back into the exact report.
package auditreport

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// A Report is one audit report, cut up.
type Report struct {
	// Sections are in the report's order. The first has no title when the
	// report opens with something else, as every one does with its header.
	Sections []Section
	// Bugs and Findings are the counts, nil when an item was not understood,
	// since a count that leaves one out would look right.
	Bugs     *int
	Findings *int
}

// A Section is one `## ` part.
type Section struct {
	Title string
	// Part is what the section holds, PartVerdict or PartFindings, "" for
	// any other
	Part   string
	Blocks []Block

	heading string // the line as written
	none    bool   // its heading says `- none`
	missed  bool   // it holds an item no shape matched
}

// A Block is a run of the report's lines, with the finding they hold.
type Block struct {
	Text    string
	Finding *Finding // nil for text
}

// A Finding is one bug, or one finding of a cluster. What the report does
// not say is empty.
type Finding struct {
	Number   string   // a bug's number, such as B3
	IDs      []string // the ids its reviewers gave it, such as cli-3
	Title    string
	State    string // verified, reported or fixed
	Severity string // high, medium or low
	Where    string // its places, as written
	Tasks    []string
	// Same is the bug a cluster's finding lists again, nil for one of its own
	Same *Finding
}

// Name is what a reader calls the finding by.
func (f *Finding) Name() string {
	if f.Number != "" {
		return f.Number
	}

	return strings.Join(f.IDs, ", ")
}

const tasksTitle = "tasks"

// The parts of a report a page draws in a way of its own.
const (
	PartVerdict  = "verdict"
	PartFindings = "findings"
)

// Parse cuts text into sections and reads its findings. It never fails: a
// text it knows nothing of is one block.
func Parse(text string) *Report {
	r := &Report{Sections: split(text)}

	var bugs, phases *Section

	for i := range r.Sections {
		s := &r.Sections[i]

		switch strings.ToLower(s.Title) {
		case "verdict":
			s.Part = PartVerdict
		case "bugs":
			s.Part = PartFindings
			s.read(true)

			if bugs == nil {
				bugs = s
			}
		case "phases":
			s.Part = PartFindings
			s.read(false)

			if phases == nil {
				phases = s
			}
		}
	}

	if bugs != nil && phases != nil {
		pair(phases.findings(), bugs.findings())
	}

	r.count(bugs, phases)
	r.tie()

	return r
}

// count is how many findings s holds, false when that is not known.
func (s *Section) count() (int, bool) {
	if s == nil || s.missed {
		return 0, false
	}

	n := len(s.findings())

	return n, n > 0 || s.none
}

func (s *Section) findings() []*Finding {
	var out []*Finding

	for _, b := range s.Blocks {
		if b.Finding != nil {
			out = append(out, b.Finding)
		}
	}

	return out
}

// All is every finding once: the bugs, then what only a cluster lists.
func (r *Report) All() []*Finding {
	var out []*Finding

	for i := range r.Sections {
		for _, f := range r.Sections[i].findings() {
			if f.Same == nil {
				out = append(out, f)
			}
		}
	}

	return out
}

// Text is the report put back together.
func (r *Report) Text() string {
	var b strings.Builder

	for _, s := range r.Sections {
		b.WriteString(s.heading)

		for _, block := range s.Blocks {
			b.WriteString(block.Text)
		}
	}

	return b.String()
}

func (r *Report) count(bugs, phases *Section) {
	n, ok := bugs.count()
	if !ok {
		return
	}

	r.Bugs = &n

	if _, ok := phases.count(); !ok {
		return
	}

	all := n

	for _, f := range phases.findings() {
		if f.Same == nil {
			all++
		}
	}

	r.Findings = &all
}

// split cuts text at each `## ` outside a code fence, a section's body one block.
func split(text string) []Section {
	out := []Section{{}}

	var body strings.Builder

	end := func() {
		if body.Len() > 0 {
			last := &out[len(out)-1]
			last.Blocks = []Block{{Text: body.String()}}
		}

		body.Reset()
	}

	for l := range lines(text) {
		if title, ok := strings.CutPrefix(l.text, "## "); ok && !l.fenced {
			end()

			title = strings.TrimSpace(title)
			name, none := strings.CutSuffix(title, " - none")
			out = append(out, Section{Title: strings.TrimSpace(name), heading: l.text, none: none})

			continue
		}

		body.WriteString(l.text)
	}

	end()

	if len(out[0].Blocks) == 0 {
		return out[1:]
	}

	return out
}

type line struct {
	text   string // its newline included
	fenced bool   // in a code fence, or its edge
}

var fenceEdge = regexp.MustCompile("^\\s*(```+|~~~+)")

func lines(text string) func(func(line) bool) {
	return func(yield func(line) bool) {
		fence := ""

		for l := range strings.Lines(text) {
			edge := ""
			if m := fenceEdge.FindStringSubmatch(l); m != nil {
				edge = m[1]
			}

			in := fence != "" || edge != ""

			switch {
			case fence == "":
				fence = edge
			case strings.HasPrefix(edge, fence) && strings.TrimSpace(l) == edge:
				fence = ""
			}

			if !yield(line{l, in}) {
				return
			}
		}
	}
}

// How a finding was opened, which says where it ends.
type opener int

const (
	noOpener opener = iota
	asBullet
	asBlock // a heading or a bold line, which owns the bullets under it
)

// read cuts a section's one block into findings and the text between them.
func (s *Section) read(bugs bool) {
	if len(s.Blocks) == 0 {
		return
	}

	var (
		out     []Block
		cur     strings.Builder
		in      opener
		head    string
		blank   bool
		pending bool // a heading of a group that has held no finding yet
	)

	end := func() {
		if cur.Len() == 0 {
			return
		}

		b := Block{Text: cur.String()}

		if in != noOpener {
			if b.Finding = finding(head, b.Text, bugs); b.Finding == nil {
				s.missed = true
			} else {
				pending = false
			}
		}

		// text on both sides of a miss is one text, or its list would be drawn in parts
		if n := len(out); b.Finding == nil && n > 0 && out[n-1].Finding == nil {
			out[n-1].Text += b.Text
		} else {
			out = append(out, b)
		}

		cur.Reset()

		in = noOpener
	}

	open := func(how opener, text string) {
		end()

		in, head = how, text
	}

	for l := range lines(s.Blocks[0].Text) {
		body := strings.TrimSpace(l.text)

		switch {
		case l.fenced:
		case strings.HasPrefix(l.text, "### "), strings.HasPrefix(l.text, "#### "), strings.HasPrefix(l.text, "##### "):
			title := strings.TrimSpace(strings.TrimLeft(l.text, "#"))

			switch {
			case bugs && (stateEnd.MatchString(title) || bugNumber.MatchString(title)),
				!bugs && idLead.MatchString(title):
				open(asBlock, title)
			default:
				end()

				s.missed = s.missed || pending
				pending = bugs
			}
		case strings.HasPrefix(l.text, "**") && !clusterName.MatchString(l.text):
			if lead := strings.TrimPrefix(body, "**"); bugNumber.MatchString(lead) || idLead.MatchString(lead) {
				open(asBlock, body)
			} else if in != asBlock {
				end()
			}
		case strings.HasPrefix(l.text, "**"):
			end()
		case strings.HasPrefix(l.text, "- ") && (in != asBlock || sibling(bugs, strings.TrimPrefix(body, "- "))):
			open(asBullet, strings.TrimPrefix(body, "- "))
		case in == asBullet && blank && body != "" && l.text[0] != ' ' && l.text[0] != '\t':
			end()
		}

		blank = body == ""

		cur.WriteString(l.text)
	}

	end()

	s.missed = s.missed || pending
	s.Blocks = out
}

const (
	idRE     = `[a-z]+(?:-[a-z]+)*-\d+`
	idListRE = idRE + `(?:(?:\s*[,/]\s*|\s+and\s+)` + idRE + `)*`
	stateRE  = `(?:verified|reported|fixed)\b`
	levelRE  = `(high|medium|low)\b`
)

var (
	// the one shape steps/audit.md gives a bug and a cluster's finding
	stepBug     = regexp.MustCompile(`^B\d+ - (.+) - (verified|reported|fixed)\b`)
	stepFinding = regexp.MustCompile(
		`^- \*\*` + idListRE + `\*\*(?: \(B\d+\))? - (.+)\n\s+severity: ` + levelRE,
	)
	siblingBug     = regexp.MustCompile(`^(?:\*\*)?B\d+ - ` + stateRE)
	siblingFinding = regexp.MustCompile(
		`^(?:\*\*)?` + idListRE + `(?:\*\*)?\s*(?:\(|-\s|:|,\s*` + levelRE + `|$)`,
	)
	clusterName = regexp.MustCompile(`^\*\*(?i:cluster|theme)\b`)
	bugNumber   = regexp.MustCompile(`^B\d+\b`)
	anyNumber   = regexp.MustCompile(`\bB\d+\b`)
	anID        = regexp.MustCompile(`\b` + idRE + `\b`)
	idLead      = regexp.MustCompile(`^` + idListRE + `(?:$|[^\w-])`)
	idList      = regexp.MustCompile(`^` + idListRE)
	stateLead   = regexp.MustCompile(`^` + stateRE + `(?:,\s*` + stateRE + `)*[.*]*`)
	stateEnd    = regexp.MustCompile(`^(.*)\s+-\s+(` + stateRE + `.*)$`)
	// what may follow the ids: a note in words or brackets, up to the first separator
	qualifier  = regexp.MustCompile(`^.*?(?:\s-\s|\s·\s|\.\s|:\s|,\s*(?:high|medium|low)\b|\.?$)`)
	levelField = regexp.MustCompile(`(?i)\bseverity:?\s+` + levelRE)
	levelAlone = regexp.MustCompile(`(?:^|\s-\s|\(|,\s*|:\s*)` + levelRE)
	idsField   = regexp.MustCompile(`(?:^|\s)ids:\s*(` + idListRE + `)`)
	inBrackets = regexp.MustCompile(`\((` + idListRE + `)[^()]*\)`)
	whereField = regexp.MustCompile(`(?im)(?:^|[\s-])where:?[ \t]+(.+?)(?:\s+-\s+target\b|\.\s+target\b|\.?[ \t]*$)`)
	place      = regexp.MustCompile(`[\w./@+-]+\.\w+:\d+(?:-\d+)?`)
	target     = regexp.MustCompile(`(?im)(?:^|[\s-])target:[ \t]*(.+)$`)
	aField     = regexp.MustCompile(
		`(?i)^(?:(?:severity|size|depends|risk|bug|where|target|ids)\b:?|(?:high|medium|low|small|large|none|bug)\b(?:[\s,;.:]|$))`,
	)
	// the places a line opens with, before it says anything
	placesLead = regexp.MustCompile(
		"^(?:`(?:[^`\\s]*/[^`\\s]*\\.\\w+|[^`\\s]*:\\d[^`\\s]*)`(?:\\s*[,;.]\\s*|\\s+and\\s+|\\s*))+",
	)
	idsEnd    = regexp.MustCompile(`\s*\(` + idListRE + `[^()]*\)$`)
	levelEnd  = regexp.MustCompile(levelRE + `$`)
	levelLead = regexp.MustCompile(`^` + levelRE + `(?:, bug)?(?: \([a-z]+\))?: `)
	// one of a list of ids has a bug of its own, so the list is several findings
	severalLead = regexp.MustCompile(`^[^.]*\(B\d+\)\s*[,/]\s*` + idRE)
	stateNote   = regexp.MustCompile(`\((?:[a-z]+, )?(` + stateRE + `)`)
	separator   = regexp.MustCompile(`\s-\s|\s·\s|\.\s+`)
	sentence    = regexp.MustCompile(`^(.+?\.)\s`)
)

// sibling says a bullet under a bold or a headed finding is a finding of its
// own, and not a line about that one.
func sibling(bugs bool, bullet string) bool {
	if bugs {
		return siblingBug.MatchString(bullet)
	}

	return siblingFinding.MatchString(bullet)
}

// written is the title, and a bug's state, of a block in the shape the step
// fixes, where both stand as they are and nothing has to be guessed. It is
// false for any other shape.
func written(head, text string, bug bool) (string, string, bool) {
	if bug {
		if m := stepBug.FindStringSubmatch(head); len(m) > 2 && strings.HasPrefix(text, "#") {
			return m[1], m[2], true
		}

		return "", "", false
	}

	if m := stepFinding.FindStringSubmatch(text); len(m) > 1 {
		return m[1], "", true
	}

	return "", "", false
}

// finding reads one block, nil when its first line is in no known shape.
func finding(head, text string, bug bool) *Finding {
	f := &Finding{}
	rest := strings.TrimSpace(head)
	lead := ""

	// a bold start holds the name, and in one shape the title too
	if inner, ok := strings.CutPrefix(rest, "**"); ok {
		if before, after, closed := strings.Cut(inner, "**"); closed {
			lead, rest = before, strings.TrimSpace(after)
		}
	}

	if lead == "" {
		lead, rest = rest, ""
	}

	f.Number = bugNumber.FindString(lead)
	lead = trimSep(strings.TrimPrefix(lead, f.Number))
	numbers := numbersOf(f.Number)

	ids := idList.FindString(lead)
	f.IDs = anID.FindAllString(ids, -1)

	if ids != "" {
		lead = strings.TrimPrefix(lead, ids)

		// the note may stand after the bold, as in `**xh-3** (B3). severity: low`
		from := &lead
		if strings.TrimSpace(lead) == "" {
			from = &rest
		}

		note := qualifier.FindString(*from)
		numbers = append(numbers, anyNumber.FindAllString(note, -1)...)

		if !bug {
			// a level the note ended at is still to be read
			*from = strings.TrimPrefix(*from, levelEnd.ReplaceAllString(note, ""))
		}
	}

	named := f.Number != "" || len(f.IDs) > 0

	// one block for several bugs is not one finding
	if !bug {
		numbers = slices.Compact(slices.Sorted(slices.Values(numbers)))
		if len(numbers) > 1 || !named || severalLead.MatchString(head) {
			return nil
		}

		if len(numbers) == 1 {
			f.Number = numbers[0]
		}

		// a bare list of ids, whose facts are in bullets of their own beside it
		if trimSep(lead) == "" && trimSep(rest) == "" && strings.Count(strings.TrimSpace(text), "\n") == 0 {
			return nil
		}
	}

	f.State = stateOf(head, lead, rest)
	if bug && !named && f.State == "" {
		return nil
	}

	first, _, _ := strings.Cut(text, "\n")

	if bug {
		for _, m := range idsField.FindAllStringSubmatch(text, -1) {
			f.IDs = append(f.IDs, anID.FindAllString(m[1], -1)...)
		}

		for _, m := range inBrackets.FindAllStringSubmatch(first, -1) {
			f.IDs = append(f.IDs, anID.FindAllString(m[1], -1)...)
		}

		f.IDs = uniq(f.IDs)
	}

	f.Severity = severityOf(text, head)
	f.Where = whereOf(text)

	if title, state, ok := written(head, text, bug); ok {
		f.Title, f.State = strings.TrimSpace(title), state
	} else {
		f.Title = cmp.Or(titleOf(lead, rest, text), f.Where, f.Name())
	}

	return f
}

func numbersOf(n string) []string {
	if n == "" {
		return nil
	}

	return []string{n}
}

func uniq(in []string) []string {
	var out []string

	for _, s := range in {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}

	return out
}

func trimSep(s string) string { return strings.Trim(s, " \t.·:-,*") }

// stateOf is the word that says how sure a bug is, one that was fixed first.
func stateOf(head, lead, rest string) string {
	said := ""

	for _, s := range []string{trimSep(lead), trimSep(rest)} {
		if m := stateLead.FindString(s); m != "" && said == "" {
			said = m
		}
	}

	if m := stateEnd.FindStringSubmatch(head); said == "" && m != nil {
		said = m[2]
	}

	if said == "" {
		// `(high, verified)`, and a cluster's `bug: yes (verified)`
		if m := stateNote.FindStringSubmatch(head); m != nil {
			said = m[1]
		}
	}

	for _, word := range []string{"fixed", "verified", "reported"} {
		if strings.Contains(said, word) {
			return word
		}
	}

	return ""
}

func severityOf(text, head string) string {
	if m := levelField.FindStringSubmatch(text); m != nil {
		return strings.ToLower(m[1])
	}

	if m := levelAlone.FindStringSubmatch(head); m != nil {
		return m[1]
	}

	return ""
}

// whereOf is the places a finding names: its where field, or without one
// each place its text cites.
func whereOf(text string) string {
	if m := whereField.FindStringSubmatch(text); len(m) > 1 && place.MatchString(m[1]) {
		return strings.ReplaceAll(strings.TrimRight(m[1], " .;"), "`", "")
	}

	return strings.Join(uniq(place.FindAllString(text, -1)), ", ")
}

// titleOf is what the block says it is about: the words of its first line
// that are no field, else the design it aims at, else its first sentence.
func titleOf(lead, rest, text string) string {
	for _, s := range []string{lead, rest} {
		s = trimSep(s)
		if m := stateEnd.FindStringSubmatch(s); m != nil {
			s = trimSep(m[1])
		}

		s = trimSep(strings.TrimPrefix(s, stateLead.FindString(s)))

		// `(high, verified) - words`
		if strings.HasPrefix(s, "(") {
			if _, after, ok := strings.Cut(s, ")"); ok {
				s = trimSep(after)
			}
		}

		// `low: words`, `medium, bug. Where: ...`
		s = strings.TrimPrefix(s, levelLead.FindString(s))
		if after, ok := strings.CutPrefix(s, placesLead.FindString(s)); ok {
			s = trimSep(after)
		}

		if s == "" || aField.MatchString(s) {
			continue
		}

		return idsEnd.ReplaceAllString(short(s), "")
	}

	if m := target.FindStringSubmatch(text); m != nil {
		return short(m[1])
	}

	_, body, _ := strings.Cut(text, "\n")
	for l := range strings.Lines(body) {
		if l = strings.TrimSpace(strings.TrimLeft(l, " \t-")); l != "" && !aField.MatchString(l) {
			return short(l)
		}
	}

	return ""
}

// short is s up to the end of its first sentence.
func short(s string) string {
	s = strings.TrimSpace(s)
	if at := separator.FindStringIndex(s); len(at) == 2 && aField.MatchString(s[at[1]:]) {
		s = s[:at[0]]
	}

	if m := sentence.FindStringSubmatch(s); len(m) > 1 && len(m[1]) > 12 {
		s = m[1]
	}

	return strings.TrimRight(s, " .:")
}

// pair finds the bug each cluster's finding lists again, by its number or by
// the same ids. An id that only one bug has is enough too, unless another
// finding is that bug already. `bug: yes` alone is no proof, since a report
// may leave such a finding out of its bugs.
func pair(cluster, bugs []*Finding) {
	taken := map[*Finding]bool{}

	for _, f := range cluster {
		if i := slices.IndexFunc(bugs, func(b *Finding) bool {
			return f.Number != "" && b.Number == f.Number || len(f.IDs) > 0 && sameIDs(b, f)
		}); i >= 0 {
			f.Same = bugs[i]
			taken[bugs[i]] = true
		}
	}

	for _, f := range cluster {
		for _, id := range f.IDs {
			if f.Same != nil {
				break
			}

			with := slices.DeleteFunc(slices.Clone(bugs), func(b *Finding) bool { return !slices.Contains(b.IDs, id) })
			if len(with) == 1 && !taken[with[0]] {
				f.Same = with[0]
			}
		}
	}
}

func sameIDs(a, b *Finding) bool {
	return slices.Equal(slices.Sorted(slices.Values(a.IDs)), slices.Sorted(slices.Values(b.IDs)))
}
