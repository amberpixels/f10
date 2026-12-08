package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditionBuild(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	// the source is found by walking up from a directory inside it
	t.Chdir(filepath.Join(root, "cli"))

	out := filepath.Join(t.TempDir(), "acme")

	got := runApp(t, "edition", "build", "--name", "acme", "--skills", "plan, ship", "--out", out).must(t)

	fields := strings.Join(strings.Fields(got), " ")

	for _, want := range []string{"edition: acme", "out: " + out, "Cut: audit"} {
		if !strings.Contains(fields, want) {
			t.Errorf("the report has no %q:\n%s", want, got)
		}
	}

	if _, err := os.Stat(filepath.Join(out, "skills", "ship", "SKILL.md")); err != nil {
		t.Errorf("no kept skill in the build: %v", err)
	}

	if _, err := os.Stat(filepath.Join(out, "skills", "review")); err == nil {
		t.Error("a cut skill was written")
	}
}

func TestEditionBuildRefuses(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--source", root, "--name", "Acme"}, `edition name "Acme"`},
		{[]string{"--source", root, "--skills", "plan,deploy"}, `unknown skill "deploy"`},
		{[]string{"--source", t.TempDir()}, "read the source's skills"},
	}

	for _, c := range cases {
		args := append([]string{"edition", "build", "--out", out}, c.args...)
		if _, err := runApp(t, args...).outErr(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}

	t.Chdir(t.TempDir())

	if _, err := runApp(t, "edition", "build").outErr(); err == nil || !strings.Contains(err.Error(), "pass --source") {
		t.Errorf("no source above the working directory: %v", err)
	}
}
