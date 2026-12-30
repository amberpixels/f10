// Package textx holds the small text helpers every command shares, so a
// column is cut, an empty value is marked and an age is spelled one way.
package textx

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
)

// Cut shortens s to n terminal columns, an ellipsis marking the cut.
// Columns, not bytes or runes, because a wide character takes two. An n
// below 1 leaves s whole, since a caller with no width has no limit.
func Cut(s string, n int) string {
	if n < 1 || Width(s) <= n {
		return s
	}

	return runewidth.Truncate(s, n, "…")
}

// Width is how many terminal columns s takes.
func Width(s string) int { return runewidth.StringWidth(s) }

// OrDash marks an empty value, so a column never collapses.
func OrDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}

// Age is a duration read at a glance: seconds under a minute, then the
// largest whole unit that fits (12m, 5h, 3d). A future time is 0s.
func Age(now, then time.Time) string {
	d := max(now.Sub(then).Round(time.Second), 0)

	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// Plural is one for a count of 1, else many.
func Plural(n int, one, many string) string {
	if n == 1 {
		return one
	}

	return many
}

// AppendNote appends note unless it is empty.
func AppendNote(notes []string, note string) []string {
	if note == "" {
		return notes
	}

	return append(notes, note)
}

// FirstLine is s up to its first newline.
func FirstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")

	return line
}

// FirstLineTrimmed is the first line of s once its leading blank lines go,
// trimmed of spaces on both ends.
func FirstLineTrimmed(s string) string {
	return strings.TrimSpace(FirstLine(strings.TrimSpace(s)))
}

// Union is a and b sorted with duplicates dropped, nil when both are empty.
func Union(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)

	return slices.Compact(out)
}

// JoinAnd joins items as a sentence does: "a", "a and b", "a, b and c".
func JoinAnd(items []string) string { return joinLast(items, " and ") }

// JoinOr joins items as a question does: "a", "a or b", "a, b or c".
func JoinOr(items []string) string { return joinLast(items, " or ") }

func joinLast(items []string, last string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}

	return strings.Join(items[:len(items)-1], ", ") + last + items[len(items)-1]
}

// HasWords reports whether text holds every word of query, in any order and
// any case. matches in ts/web/src/kit/options.ts is the same rule for f10 web.
func HasWords(text, query string) bool {
	text = strings.ToLower(text)

	for w := range strings.FieldsSeq(strings.ToLower(query)) {
		if !strings.Contains(text, w) {
			return false
		}
	}

	return true
}

// Slug is title lower-cased, with every run of other characters one hyphen.
// It is cut at the last hyphen at or before maxLen, so no word is split. With
// no such hyphen it is cut hard at maxLen.
func Slug(title string, maxLen int) string {
	var (
		b   strings.Builder
		gap bool
	)

	for _, r := range strings.ToLower(title) {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			gap = true

			continue
		}

		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}

		gap = false

		b.WriteRune(r)
	}

	slug := b.String()
	if len(slug) <= maxLen {
		return slug
	}

	if slug[maxLen] == '-' {
		return slug[:maxLen]
	}

	if i := strings.LastIndexByte(slug[:maxLen], '-'); i > 0 {
		return slug[:i]
	}

	return slug[:maxLen]
}
