package findings

import (
	"slices"
	"strings"
)

// commitKey is the line that names the commit holding a fix.
const commitKey = "commit"

// waiting stands in for the commit of a fix resolve left uncommitted. It
// tells such a fix from one that changed no code.
const waiting = "working tree"

// WithCommit is a findings file's text with a commit line under each block in
// blocks, which are positions in Findings, in place of the mark of a fix that
// waited. Everything else stays as written.
func WithCommit(text string, blocks []int, sha string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines)+len(blocks))
	block, last, in := -1, 0, false

	// the line goes under the block's last text, before the blank lines
	end := func() {
		if in && slices.Contains(blocks, block) {
			out = slices.Insert(out, last, commitKey+": "+sha)
		}

		in = false
	}

	section := ""

	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t\r")

		if name, ok := strings.CutPrefix(trimmed, "## "); ok {
			end()

			section = strings.ToLower(strings.TrimSpace(name))
		} else if (section == "findings" || section == "prior round") && heading.MatchString(trimmed) {
			end()

			block++
			in = true
		}

		if in && trimmed == commitKey+": "+waiting && slices.Contains(blocks, block) {
			continue
		}

		out = append(out, line)

		if trimmed != "" {
			last = len(out)
		}
	}

	end()

	return strings.Join(out, "\n")
}

// Unrecorded is the positions in Findings of the fixes with no commit yet.
func (f *File) Unrecorded() []int {
	var out []int

	for i, fd := range f.Findings {
		if fd.Counts() && fd.Word() == "fix" && fd.Commit == "" {
			out = append(out, i)
		}
	}

	return out
}
