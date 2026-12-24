package hostops

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/callout"
	"github.com/amberpixels/f10/cli/internal/mdline"
)

// AfterIn is the id the body's After: line names, or "": bare or as a link
// to the task, with emphasis or code marks around either part ignored.
func AfterIn(body string) string { return KeyIn(body, "after") }

// KeyIn is the id the body's first `<key>: <id>` line names. It reads the
// line as AfterIn reads After:, so a files tracker's Parent: parses alike.
// A line of the original request in a callout names nothing.
func KeyIn(body, key string) string {
	for _, line := range callout.Outside(body) {
		if id := KeyID(line, key); id != "" {
			return id
		}
	}

	return ""
}

// AfterID is the id one line names as an After: line, or "".
func AfterID(line string) string { return KeyID(line, "after") }

// KeyID is the id one line names as a `<key>:` line, or "".
func KeyID(line, want string) string {
	line = strings.TrimRight(line, "\r")
	if line == "" || line[0] == ' ' || line[0] == '\t' {
		return ""
	}

	key, value, ok := mdline.Cut(line, ":")
	if !ok || !strings.EqualFold(key, want) {
		return ""
	}

	id := mdline.Bare(value)

	// the link's text, never its url, names the id, so a moved task still
	// names its base
	if text, ok := strings.CutPrefix(id, "["); ok && strings.Contains(text, "](") {
		text, url, _ := strings.Cut(text, "](")
		if !strings.HasSuffix(url, ")") || strings.ContainsAny(url, " \t") {
			return ""
		}

		text, _, _ = strings.Cut(text, ":")
		id = strings.TrimSpace(text)
	}

	if id == "" || strings.ContainsAny(id, " \t[]") {
		return ""
	}

	return id
}

// WithAfter is body with its first After: line naming id, appended as a
// line of its own when the body has none; an id of "" drops the line.
func WithAfter(body, id string) string { return WithKey(body, "After", id) }

// WithKey is WithAfter for any `<key>:` line.
func WithKey(body, key, id string) string {
	lines := strings.Split(body, "\n")

	for i, line := range callout.Outside(body) {
		if KeyID(line, key) == "" {
			continue
		}

		if id == "" {
			return strings.Join(append(lines[:i], lines[i+1:]...), "\n")
		}

		lines[i] = key + ": " + id

		return strings.Join(lines, "\n")
	}

	if id == "" {
		return body
	}

	return strings.TrimRight(body, "\n") + "\n\n" + key + ": " + id + "\n"
}
