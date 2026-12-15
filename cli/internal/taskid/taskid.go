// Package taskid is the grammar of a task id: a prefix of letters and
// digits, a dash, a number. Every reader builds its pattern from these
// fragments, so they differ only where their input does.
package taskid

import (
	"regexp"
	"strconv"
	"strings"
)

// The prefix as three readers see it. Typed is what a user types as a
// reference, any case. Word is the first word of a skill argument, where a
// prefix holding a digit counts only upper-case, so `x86-64` opening a
// description stays a description. Declared is the format a project
// declares and `f10 init` writes back, upper-case and two to ten long.
const (
	Typed    = `[A-Za-z][A-Za-z0-9]*`
	Word     = `(?:[A-Za-z]+|[A-Z][A-Z0-9]*)`
	Declared = `[A-Z][A-Z0-9]{1,9}`
)

// Transient is the number of a task kept only on this machine: `T` and its
// own counter. No tracker id parses as one, because Reference takes digits.
const Transient = `[Tt]\d+`

// Reference is a typed task reference: a bare number, `#123`, or a
// prefixed id in any case, the prefix and the number captured.
const Reference = `(?:(` + Typed + `)-)?#?(\d+)`

var (
	referenceRE = regexp.MustCompile(`^` + Reference + `$`)
	wordRE      = regexp.MustCompile(`^` + Word + `-(?:\d+|` + Transient + `)$`)
	transientRE = regexp.MustCompile(`^(?:(` + Typed + `)-)?(` + Transient + `)$`)
	numberRE    = regexp.MustCompile(`^\d+$`)
	declaredRE  = regexp.MustCompile(`^` + Declared + `$`)
)

// Parse splits a typed reference into its prefix, "" when bare, and number.
func Parse(token string) (string, string, bool) {
	m := referenceRE.FindStringSubmatch(token)
	if m == nil {
		return "", "", false
	}

	return m[1], m[2], true
}

// ParseTransient splits a transient reference into its prefix, "" when
// bare, and its number as ids spell it, `T12`.
func ParseTransient(token string) (string, string, bool) {
	m := transientRE.FindStringSubmatch(token)
	if m == nil {
		return "", "", false
	}

	return m[1], strings.ToUpper(m[2]), true
}

// IsTransient reports an id of the transient form, prefixed or bare.
func IsTransient(id string) bool { return transientRE.MatchString(id) }

// IsWord reports a prefixed id as the first word of a skill argument reads it.
func IsWord(token string) bool { return wordRE.MatchString(token) }

// IsNumber reports a bare issue number.
func IsNumber(token string) bool { return numberRE.MatchString(token) }

// RequestNumber reads a PR or MR number as a host writes it (#12, !12) or
// bare (12); anything else, `none` included, is 0.
func RequestNumber(text string) int {
	n := strings.TrimSpace(text)
	if strings.HasPrefix(n, "#") || strings.HasPrefix(n, "!") {
		n = n[1:]
	}

	if !IsNumber(n) {
		return 0
	}

	v, _ := strconv.Atoi(n)

	return v
}

// ValidPrefix reports a prefix a project may declare.
func ValidPrefix(prefix string) bool { return declaredRE.MatchString(prefix) }
