package layout

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// includeStepRe finds the steps a skill's include fences name.
var includeStepRe = regexp.MustCompile(`steps/([a-z][a-z-]*)\.md`)

// Claude Code spills a `!` line's output past 30,000 characters to a file, so
// the project load a skill's facts line prints, its carried steps' overlays
// included, stays under 25,000, leaving room for a project's own project.md
// and overlays, which this temp repo has none of.
func TestLoadsFitOneOutput(t *testing.T) {
	const budget = 25000

	script := scriptPath(t)
	root := filepath.Join(filepath.Dir(script), "..")

	skills, err := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	repo := mkRepo(t)

	for _, f := range skills {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		var steps []string

		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.HasPrefix(line, "<!-- edition: include ") {
				for _, m := range includeStepRe.FindAllStringSubmatch(line, -1) {
					steps = append(steps, m[1])
				}
			}
		}

		cmd := exec.Command("bash", append([]string{script}, steps...)...)
		cmd.Dir = repo
		cmd.Env = append(withoutPathAndHome(os.Environ()), "HOME="+t.TempDir(), "PATH="+pathWithoutF10())

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("f10-load-project.sh %s: %v", strings.Join(steps, " "), err)
		}

		if n := len([]rune(string(out))); n > budget {
			rel, _ := filepath.Rel(root, f)
			t.Errorf("%s: its project load prints %d characters, over the %d budget", rel, n, budget)
		}
	}
}
