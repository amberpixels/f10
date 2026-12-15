package edition

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// binNames lists the files in root's bin/.
func binNames(t *testing.T, root string) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(root, "bin"))
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names
}

// Each plugin puts its bin/ on the session's PATH, so a name two editions
// share is answered by whichever comes first.
func TestCustomBuildSharesNoBinName(t *testing.T) {
	custom := binNames(t, build(t, "acme", nil))

	for _, name := range binNames(t, build(t, DefaultName, nil)) {
		if slices.Contains(custom, name) {
			t.Errorf("acme's bin/ holds %s, the default edition's name", name)
		}
	}

	if !slices.Contains(custom, "acme") || !slices.Contains(custom, "acme-state.sh") {
		t.Errorf("acme's bin/ = %v, want acme and acme-state.sh", custom)
	}
}

// A file name the build changed must change wherever built text types it,
// hooks.json included, or the text names a file the plugin does not hold.
func TestCustomBuildNamesNoSourceBinFile(t *testing.T) {
	out := build(t, "acme", nil)
	source := binNames(t, repoRoot)

	for _, rel := range files(t, out) {
		if strings.HasPrefix(rel, "bin"+string(filepath.Separator)) {
			continue
		}

		data, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatal(err)
		}

		for i, line := range bytes.Split(data, []byte("\n")) {
			for _, name := range source {
				needle := name
				if name == DefaultName {
					needle = "}/bin/" + name
				}

				if bytes.Contains(line, []byte(needle)) ||
					name == DefaultName && bytes.Contains(line, []byte(`"/bin/`+name)) {
					t.Errorf("%s:%d names bin/%s, which acme's build does not hold: %s", rel, i+1, name, line)
				}
			}
		}
	}
}

// With raw f10 and a custom edition both on PATH, in either order, each name
// an edition's skills type reaches the binary as that edition, which is what
// picks its state directory.
func TestTwoEditionsOnPathKeepTheirOwnNames(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	acme := build(t, "acme", nil)
	log := filepath.Join(t.TempDir(), "calls")
	stub := filepath.Join(t.TempDir(), "stub")

	script := "#!/bin/sh\nprintf '%s %s\\n' \"$F10_EDITION\" \"$*\" >>\"" + log + "\"\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	typed := "f10-state.sh set plan running; acme-state.sh set plan running; f10 status; acme status"
	want := "f10 state set plan running\nacme state set plan running\nf10 status\nacme status\n"

	for _, dirs := range [][]string{{root, acme}, {acme, root}} {
		_ = os.Remove(log)

		cmd := exec.CommandContext(t.Context(), "bash", "-c", typed)
		cmd.Env = append(os.Environ(),
			"PATH="+filepath.Join(dirs[0], "bin")+":"+filepath.Join(dirs[1], "bin")+":"+os.Getenv("PATH"),
			"F10_SHIM_BIN="+stub, "F10_BIN_DIR="+t.TempDir(), "HOME="+t.TempDir(),
		)

		out, _ := cmd.CombinedOutput()
		got, _ := os.ReadFile(log)

		if string(got) != want {
			t.Errorf("with %s first on PATH the binary saw\n%swant\n%s%s", filepath.Base(dirs[0]), got, want, out)
		}
	}
}

// A team's step may be named with digits and underscores, and a reference to
// it is held to the closure check like any other.
func TestStepNamesWithDigitsAreChecked(t *testing.T) {
	t.Parallel()

	if got := Delegations("as `steps/e2e_2.md` says"); !slices.Equal(got, []string{"e2e_2"}) {
		t.Errorf("Delegations = %v, want e2e_2", got)
	}

	if got := BoldSteps("Follow the **e2e_2** step", []string{"e2e_2"}); !slices.Equal(got, []string{"e2e_2"}) {
		t.Errorf("BoldSteps = %v, want e2e_2", got)
	}

	errs := checkFile("skills/ship/SKILL.md", "Follow the **e2e_2** step.\n", t.TempDir(), []string{"e2e_2"}, nil, nil)
	if len(errs) != 1 || !strings.Contains(errs[0], "follows the e2e_2 step") {
		t.Errorf("a followed step the file does not include passed the check: %v", errs)
	}
}

// A hook that runs a file the build does not hold fails the build.
func TestCheckReadsTheHooks(t *testing.T) {
	t.Parallel()

	out := t.TempDir()

	hooks := `{"command": "\"${CLAUDE_PLUGIN_ROOT}\"/bin/f10 hook"}` + "\n"
	if err := writeFile(filepath.Join(out, hooksFile), []byte(hooks), 0o644); err != nil {
		t.Fatal(err)
	}

	errs, err := checkHooks(out)
	if err != nil || len(errs) != 1 || !strings.Contains(errs[0], "bin/f10, which the build does not write") {
		t.Fatalf("checkHooks = %v, %v", errs, err)
	}

	if err := writeFile(filepath.Join(out, "bin", "f10"), nil, 0o755); err != nil {
		t.Fatal(err)
	}

	if errs, err := checkHooks(out); err != nil || len(errs) != 0 {
		t.Errorf("checkHooks = %v, %v, want none once the file is there", errs, err)
	}
}
