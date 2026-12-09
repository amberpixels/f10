package layout

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// The edition build holds every built skill to the steps it follows
// (edition.Check). These tests hold the source: every step it names exists,
// and no prose loads a step at run time, since the build carries the text.

var (
	stepRefRe = regexp.MustCompile("`steps/([a-z][a-z-]*)\\.md`")
	// a load call naming steps. --overlays never matches, because it reads only
	// another checkout's overlays (standup, per project).
	loadCallRe = regexp.MustCompile("f10-load-project\\.sh((?: [a-z][a-z-]*)+)[`;)]")
)

type mdLine struct {
	where string
	text  string
}

func readLines(t *testing.T, root, rel string) []mdLine {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}

	var lines []mdLine
	for i, text := range strings.Split(string(raw), "\n") {
		lines = append(lines, mdLine{where: fmt.Sprintf("%s:%d", rel, i+1), text: text})
	}

	return lines
}

// proseLines reads every markdown file the build renders or includes.
func proseLines(t *testing.T, root string) map[string][]mdLine {
	t.Helper()

	files := map[string][]mdLine{}

	for _, pattern := range []string{"steps/*.md", "conventions/*.md", "modes/*.md", "skills/*/SKILL.md", "subagents/*.md"} {
		found, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatalf("glob: %v", err)
		}

		for _, f := range found {
			rel, _ := filepath.Rel(root, f)
			files[rel] = readLines(t, root, rel)
		}
	}

	return files
}

func TestStepReferences(t *testing.T) {
	root := filepath.Join(filepath.Dir(scriptPath(t)), "..")

	stepFiles, err := filepath.Glob(filepath.Join(root, "steps", "*.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	var steps []string
	for _, f := range stepFiles {
		steps = append(steps, strings.TrimSuffix(filepath.Base(f), ".md"))
	}

	for _, lines := range proseLines(t, root) {
		for _, l := range lines {
			for _, m := range stepRefRe.FindAllStringSubmatch(l.text, -1) {
				if !slices.Contains(steps, m[1]) {
					t.Errorf("%s: names steps/%s.md, which does not exist", l.where, m[1])
				}
			}
		}
	}
}

// A step's text is in the built skill, so prose loads overlays only where no
// facts line ran: a subagent brief's first call and start's propose path.
// Standup's --overlays call reads another checkout, and loadCallRe skips it.
func TestNoRunTimeStepLoads(t *testing.T) {
	root := filepath.Join(filepath.Dir(scriptPath(t)), "..")

	allowed := map[string]bool{
		"subagents/review-local.md": true,
		"subagents/judge.md":        true,
		"subagents/audit.md":        true,
		"skills/start/SKILL.md":     true,
	}

	for rel, lines := range proseLines(t, root) {
		for _, l := range lines {
			if strings.Contains(l.text, "f10-load-conventions") {
				t.Errorf("%s: names f10-load-conventions.sh, which the build replaced", l.where)
			}

			if loadCallRe.MatchString(l.text) && !allowed[rel] {
				t.Errorf("%s: loads a step at run time; include the step in the skill instead", l.where)
			}
		}
	}
}

func TestStepReferenceExtractors(t *testing.T) {
	steps := []string{"commit", "judge", "review"}

	cases := []struct {
		line string
		refs []string
		bold []string
	}{
		{line: "commit as `steps/commit.md` point 2 says", refs: []string{"commit"}},
		{line: "discuss as brainstorm does (`steps/judge.md` points 3 to 6)", refs: []string{"judge"}},
		{line: "detect as `steps/review.md` does", refs: []string{"review"}},
		{line: "The local alternative to `steps/commit.md` and `steps/judge.md`:", refs: nil},
		{line: "(`steps/review.md` → **As a guard**)", refs: nil},
		{line: "as `steps/review-ci.md` point 4 says", refs: []string{"review-ci"}},
		{line: "2. Follow the **review** step, then **Arguments**", bold: []string{"review"}},
	}

	for _, c := range cases {
		if got := edition.Delegations(c.line); !slices.Equal(got, c.refs) {
			t.Errorf("Delegations(%q) = %v, want %v", c.line, got, c.refs)
		}

		if got := edition.BoldSteps(c.line, steps); !slices.Equal(got, c.bold) {
			t.Errorf("BoldSteps(%q) = %v, want %v", c.line, got, c.bold)
		}
	}
}

// The binary resolves verify and the load prints it, so the fallback ladder
// stays out of the prose a run reads, where copies drift apart.
func TestNoVerifyLadderInProse(t *testing.T) {
	root := filepath.Join(filepath.Dir(scriptPath(t)), "..")

	for _, dir := range []string{"steps", "skills", "conventions", "modes"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
				return err
			}

			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}

			if strings.Contains(string(data), "a `justfile` means") {
				t.Errorf("%s repeats the verify fallback: read the load's `verify:` line instead", path)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}
