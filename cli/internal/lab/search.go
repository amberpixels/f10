package lab

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"unicode/utf8"
)

// A Match is one line of a run's after tree that holds the query.
type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Matches is a search's answer. Truncated says the limit cut it short.
type Matches struct {
	Matches   []Match `json:"matches"`
	Truncated bool    `json:"truncated"`
}

const (
	// a file past this is generated or data, and its lines would drown the rest
	searchMaxFile = 1 << 20
	// a line longer than this is cut, so one minified line cannot fill the page
	searchMaxLine = 300
)

// Search finds query, case-insensitively and literally, in every file of
// run's after tree. It reads through the Run interface, so any source gets it.
// Links and binary files are skipped, and it stops after limit matches.
func Search(ctx context.Context, run Run, query string, limit int) (Matches, error) {
	out := Matches{Matches: []Match{}}

	files, err := run.Files(ctx)
	if err != nil {
		return out, err
	}

	needle := strings.ToLower(query)

	for _, f := range files {
		if f.Status == Deleted || f.Link {
			continue
		}

		if err := ctx.Err(); err != nil {
			return out, err
		}

		body, err := run.Content(ctx, After, f.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return out, err
		}

		if len(body) > searchMaxFile || bytes.IndexByte(body[:min(len(body), 8<<10)], 0) >= 0 {
			continue
		}

		for i, line := range strings.Split(string(body), "\n") {
			if !strings.Contains(strings.ToLower(line), needle) {
				continue
			}

			if len(out.Matches) == limit {
				out.Truncated = true

				return out, nil
			}

			text := cut(strings.TrimRight(line, "\r"))
			out.Matches = append(out.Matches, Match{Path: f.Path, Line: i + 1, Text: text})
		}
	}

	return out, nil
}

// cut shortens a line to searchMaxLine bytes on a rune boundary.
func cut(s string) string {
	if len(s) <= searchMaxLine {
		return s
	}

	n := searchMaxLine
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n] + "…"
}
