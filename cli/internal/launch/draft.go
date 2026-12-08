package launch

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amberpixels/f10/cli/internal/agentctl"
	"github.com/amberpixels/f10/cli/internal/agents"
)

// ErrDraftPending matches, under errors.Is, a prompt held back because the
// agent's input box holds text a person typed: Enter would submit both.
var ErrDraftPending = errors.New("a draft is in the input box")

// A DraftError is a prompt not sent, and why.
type DraftError struct{ Reason string }

func (e *DraftError) Error() string { return e.Reason }

func (*DraftError) Is(target error) bool { return target == ErrDraftPending }

// DraftNote is the wait a held-back prompt shows, "" for none.
func DraftNote(err error) string {
	if de, ok := errors.AsType[*DraftError](err); ok {
		return "waiting: " + de.Reason
	}

	return ""
}

// CheckDraft refuses with a DraftError while the task's agent shows a draft
// in its input box. Ctrl+S would move the draft aside, but Claude Code keeps
// one stash slot and a second stash overwrites the first, so f10 only waits.
func CheckDraft(ctx context.Context, path, id, suffix string) error {
	agent := agents.Agents(path)

	err := checkDraft(ctx, agent, agentctl.AgentName(id, suffix, path))
	if errors.Is(err, agentctl.ErrAgentNotFound) {
		err = checkDraft(ctx, agent, agentctl.BareAgentName(id, suffix))
	}

	return err
}

func checkDraft(ctx context.Context, b agentctl.Backend, name string) error {
	r, ok := b.(agentctl.DraftReader)
	if !ok {
		return nil
	}

	screen, err := r.ScreenANSI(ctx, name)
	if errors.Is(err, agentctl.ErrAgentNotFound) {
		return err
	}

	// sending blind is what puts a draft in the prompt
	if err != nil {
		return &DraftError{Reason: "could not read the input box: " + err.Error()}
	}

	if draft, _ := InputDraft(screen); draft != "" {
		return &DraftError{Reason: ErrDraftPending.Error()}
	}

	return nil
}

// InputDraft is the text a person typed into Claude's input box on an ANSI
// screen, "" for an empty box. Dimmed text is a suggestion or a placeholder,
// and an inverse cell on blank or dimmed text is the cursor, so neither
// counts. A screen with no box reads false.
func InputDraft(screen string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(screen, "\r", ""), "\n")

	var rules []int

	for i, l := range lines {
		if isRule(stripANSI(l)) {
			rules = append(rules, i)
		}
	}

	if len(rules) < 2 {
		return "", false
	}

	var typed []string

	for _, l := range lines[rules[len(rules)-2]+1 : rules[len(rules)-1]] {
		typed = append(typed, typedText(l))
	}

	box := strings.TrimLeftFunc(strings.Join(typed, "\n"), unicode.IsSpace)
	box = strings.TrimPrefix(box, "❯")

	return strings.TrimSpace(box), true
}

// sgr is the styling an ANSI line has reached.
type sgr struct{ dim, inverse bool }

func (s *sgr) apply(params string) {
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		switch ps[i] {
		case "", "0":
			*s = sgr{}
		case "2":
			s.dim = true
		case "22":
			s.dim = false
		case "7":
			s.inverse = true
		case "27":
			s.inverse = false
		case "38", "48", "58":
			// a colour's own arguments are not styles
			if i+1 < len(ps) && ps[i+1] == "5" {
				i += 2
			} else if i+1 < len(ps) && ps[i+1] == "2" {
				i += 4
			}
		}
	}
}

// typedText is a line with its escapes, dimmed runs and cursor cells dropped.
// The cursor is an inverse cell: on a blank, on dimmed text, or plain just
// before a dimmed run, where it sits on a suggestion's first letter.
func typedText(line string) string {
	var (
		out    strings.Builder
		cursor []rune
		style  sgr
	)

	walkANSI(line, func(params string, final byte) {
		if final == 'm' {
			style.apply(params)
		}
	}, func(r rune) {
		switch {
		case style.dim:
			cursor = nil
		case style.inverse:
			if !unicode.IsSpace(r) {
				cursor = append(cursor, r)
			}
		default:
			out.WriteString(string(cursor))
			out.WriteRune(r)

			cursor = nil
		}
	})

	return out.String() + string(cursor)
}

func stripANSI(line string) string {
	var out strings.Builder

	walkANSI(line, func(string, byte) {}, func(r rune) { out.WriteRune(r) })

	return out.String()
}

// walkANSI calls csi for each CSI sequence (its parameters and final byte)
// and text for each printed rune; other escapes (OSC, two-byte) are skipped.
func walkANSI(s string, csi func(params string, final byte), text func(rune)) {
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			r, n := utf8.DecodeRuneInString(s[i:])
			text(r)

			i += n

			continue
		}

		i++
		if i >= len(s) {
			return
		}

		switch s[i] {
		case '[':
			j := i + 1
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}

			if j >= len(s) {
				return
			}

			csi(s[i+1:j], s[j])
			i = j + 1
		case ']':
			end := strings.IndexAny(s[i:], "\a\x1b")
			if end < 0 {
				return
			}

			i += end + 1
			if s[i-1] == 0x1b && i < len(s) && s[i] == '\\' {
				i++
			}
		default:
			i++
		}
	}
}
