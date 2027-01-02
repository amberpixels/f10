package asks

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// An Ask is one question set a driven agent, or a drive's finish, stopped on.
type Ask struct {
	Task      string     `yaml:"task"              json:"task"`          // "" for a skill run that has no task
	Run       string     `yaml:"run,omitempty"     json:"run,omitempty"` // that run's skill, such as audit
	URL       string     `yaml:"url,omitempty"     json:"url,omitempty"`
	Root      string     `yaml:"root"              json:"root"`              // the storage root
	Main      string     `yaml:"main,omitempty"    json:"main,omitempty"`    // the main checkout, where a drive is resumed from
	Project   string     `yaml:"project,omitempty" json:"project,omitempty"` // the main checkout's basename, for display
	Worktree  string     `yaml:"worktree"          json:"worktree"`          // the asking agent's checkout
	Suffix    string     `yaml:"suffix,omitempty"  json:"suffix,omitempty"`  // the agent's name suffix, for a second attempt at a task
	Pane      string     `yaml:"pane,omitempty"    json:"pane,omitempty"`    // the asking agent's herdr pane, reported blocked while open
	Session   string     `yaml:"session,omitempty" json:"session,omitempty"` // the asking agent's session, whose run says whether it went on
	Drive     int        `yaml:"drive,omitempty"   json:"drive,omitempty"`   // the drive whose task asks, 0 for none
	Skill     string     `yaml:"skill,omitempty"   json:"skill,omitempty"`   // where it asked; finish for finish's own question
	Text      string     `yaml:"text"              json:"text"`              // the ask as written, one line
	Context   string     `yaml:"context,omitempty" json:"context,omitempty"` // background kept apart from the questions
	Questions []Question `yaml:"questions"         json:"questions"`
	AskedAt   time.Time  `yaml:"asked_at"          json:"asked_at"`
	// ToldAt is when the user was notified. A raise that tells no one leaves
	// it unset, so the next raise that may notify still does.
	ToldAt time.Time `yaml:"told_at,omitempty" json:"told_at,omitzero"`

	Answer     string    `yaml:"answer,omitempty"      json:"answer,omitempty"` // what the agent, or finish, receives
	By         string    `yaml:"by,omitempty"          json:"by,omitempty"`     // which way in answered it
	AnsweredAt time.Time `yaml:"answered_at,omitempty" json:"answered_at,omitzero"`
	// DeliveredAt is when the answer reached the agent: at once when typed in
	// its pane or prompted by the answering command, else when a drive sends it
	DeliveredAt time.Time `yaml:"delivered_at,omitempty" json:"delivered_at,omitzero"`
	// TakenAt is when a drive acted on the answer, so no later run of it
	// acts again
	TakenAt time.Time `yaml:"taken_at,omitempty" json:"taken_at,omitzero"`
}

// Subject is what the ask is about, as every way in names it: its task, or
// the skill of a run that has none. It also keys the ask and names its agent.
func (a *Ask) Subject() string { return cmp.Or(a.Task, a.Run) }

// An Inbox is the asks a list shows, open then answered, with the task
// urls known for them by display project and task id, so a terminal's list
// links them.
type Inbox struct {
	Open     []Ask                        `json:"open"`
	Answered []Ask                        `json:"answered"`
	Links    map[string]map[string]string `json:"links,omitempty"`
}

// Ways in an ask was answered by.
const (
	ByPane      = "pane"      // typed in the agent's own pane
	ByAsks      = "asks"      // f10 inbox answer, or its walk
	BySkill     = "skill"     // /f10:inbox
	ByDrive     = "drive"     // f10 start --answer
	ByCancelled = "cancelled" // its drive was cancelled
	ByAPI       = "api"       // a client of the control-plane API
	ByGone      = "gone"      // nobody: its agent went on without an answer, or is gone
)

// A Question is one numbered question of an ask; Options[0] is the default.
type Question struct {
	N       int      `json:"n"                 yaml:"n"`
	Text    string   `json:"text"              yaml:"text"`
	Options []string `json:"options,omitempty" yaml:"options,omitempty"`
	// Choices are Options cut into label and hint, one for each. They are
	// set when the ask is parsed and only where one has a hint, so a question
	// stored before them shows its options whole
	Choices []Choice `json:"choices,omitempty" yaml:"choices,omitempty"`
}

// A Choice is one option as it is drawn: what it is, and what happens then.
type Choice struct {
	Label string `json:"label"          yaml:"label"`
	Hint  string `json:"hint,omitempty" yaml:"hint,omitempty"`
}

// Choice is option i as it is drawn, whole where no parts were kept.
func (q Question) Choice(i int) Choice {
	if i < len(q.Choices) {
		return q.Choices[i]
	}

	return Choice{Label: q.Options[i]}
}

// choiceOf cuts an option written as "merge now - the app restarts", the form
// modes/driven.md gives to agents, at its first spaced hyphen.
func choiceOf(option string) Choice {
	if label, hint, ok := strings.Cut(option, " - "); ok && label != "" {
		return Choice{Label: label, Hint: hint}
	}

	return Choice{Label: option}
}

// Default is the answer the question takes when none is given.
func (q Question) Default() string {
	if len(q.Options) > 0 {
		return q.Options[0]
	}

	return ""
}

var numbered = regexp.MustCompile(`(?:^|\s)(\d+)\.\s`)

var options = regexp.MustCompile(`\[([^\[\]]*\|[^\[\]]*|[^\[\]|]+)\]\s*$`)

// Parse splits `1. Reuse the plan? [reuse | re-plan] 2. ...` into questions.
// Text with no question numbered 1 is one free-text question, so an odd ask
// still reaches the user whole. Split also keeps the prose before question 1.
func Parse(text string) []Question {
	_, qs := Split(text)

	return qs
}

// Split is Parse that also returns the prose before question 1, the
// background an agent wrote first, so it never swallows the questions.
func Split(text string) (string, []Question) {
	text = strings.TrimSpace(text)

	locs := numbered.FindAllStringSubmatchIndex(text, -1)

	var qs []Question

	for i, loc := range locs {
		n, _ := strconv.Atoi(text[loc[2]:loc[3]])
		if n != len(qs)+1 {
			continue
		}

		end := len(text)
		for _, next := range locs[i+1:] {
			if m, _ := strconv.Atoi(text[next[2]:next[3]]); m == n+1 {
				end = next[0]

				break
			}
		}

		qs = append(qs, question(n, text[loc[1]:end]))
	}

	if len(qs) == 0 {
		return "", []Question{question(1, text)}
	}

	// prose before question 1 is background only when it ends a sentence,
	// so "merge after 1. lint passes?" stays one question
	var prose string

	for _, loc := range locs {
		if n, _ := strconv.Atoi(text[loc[2]:loc[3]]); n == 1 {
			prose = strings.TrimSpace(text[:loc[0]])

			break
		}
	}

	if prose != "" && (!strings.ContainsAny(prose[len(prose)-1:], ".:?!)") || choicesOnly(qs)) {
		return "", []Question{question(1, text)}
	}

	return prose, qs
}

// choicesOnly reports numbered items that read as a question's choices,
// "Options: 1. leave it 2. fix it", not questions: none asks or offers options.
func choicesOnly(qs []Question) bool {
	for _, q := range qs {
		if len(q.Options) > 0 || strings.HasSuffix(q.Text, "?") {
			return false
		}
	}

	return true
}

// choiceList matches choices written in a question's prose, which Parse
// cannot offer. It finds an "Options:" label and "1) 2)", "1. 2." or "a) b)" runs.
var choiceList = regexp.MustCompile(
	`(?i)\boptions?\s*:|(?:^|\s)\(?1[.)]\s.*\s\(?2[.)]\s|(?:^|\s)\(?a\)\s.*\s\(?b\)\s`,
)

// Lint names each question that lists choices in its text but has no
// bracketed options, so the walk could not offer them as choices.
func Lint(qs []Question) []string {
	var out []string

	for _, q := range qs {
		if len(q.Options) == 0 && choiceList.MatchString(q.Text) {
			out = append(out, fmt.Sprintf(
				"question %d lists choices in its text, which the inbox cannot offer; ask again with them in brackets, "+
					"background as the second argument: ask \"%d. <question>? [first | second]\" \"<context>\"",
				q.N,
				q.N,
			))
		}
	}

	return out
}

func question(n int, body string) Question {
	body = strings.TrimSpace(body)
	q := Question{N: n, Text: body}

	m := options.FindStringSubmatchIndex(body)
	if m == nil {
		return q
	}

	for o := range strings.SplitSeq(body[m[2]:m[3]], "|") {
		if o = strings.TrimSpace(o); o != "" {
			q.Options = append(q.Options, o)
			q.Choices = append(q.Choices, choiceOf(o))
		}
	}

	if !slices.ContainsFunc(q.Choices, func(c Choice) bool { return c.Hint != "" }) {
		q.Choices = nil
	}

	q.Text = strings.TrimSpace(body[:m[0]])

	return q
}

// Resolve maps value to an option by letter (`b`), number (`2`) or text;
// free text answers only a question without options, so a typo never picks
// a choice.
func Resolve(q Question, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("question %d needs an answer", q.N)
	}

	if len(q.Options) == 0 {
		return value, nil
	}

	if len(value) == 1 && value[0] >= 'a' && int(value[0]-'a') < len(q.Options) {
		return q.Options[value[0]-'a'], nil
	}

	if i, err := strconv.Atoi(value); err == nil && i >= 1 && i <= len(q.Options) {
		return q.Options[i-1], nil
	}

	for _, o := range q.Options {
		if strings.EqualFold(o, value) {
			return o, nil
		}
	}

	return "", fmt.Errorf("question %d takes %s, not %q", q.N, Letters(q.Options), value)
}

// Letters lists options as `a) reuse, b) re-plan`.
func Letters(opts []string) string {
	parts := make([]string, len(opts))
	for i, o := range opts {
		parts[i] = string(rune('a'+i)) + ") " + o
	}

	return strings.Join(parts, ", ")
}

// Format renders answers, by question number, as `1. re-plan 2. wait`,
// numbered as the ask was; a question with no answer takes its default.
func Format(qs []Question, answers map[int]string) string {
	parts := make([]string, 0, len(qs))

	for _, q := range qs {
		a := answers[q.N]
		if a == "" {
			a = q.Default()
		}

		parts = append(parts, strconv.Itoa(q.N)+". "+a)
	}

	return strings.Join(parts, " ")
}
