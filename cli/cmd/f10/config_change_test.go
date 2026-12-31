package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

func TestConfigGetSetUnset(t *testing.T) {
	user, dir := t.TempDir(), t.TempDir()
	t.Setenv(storage.UserDirEnv, user)
	testkit.InitRepo(t, dir, "main")

	file := filepath.Join(dir, ".f10", "instructions", "project.md")

	put := func(body string) {
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	config := func(args ...string) appRun { return runApp(t, append([]string{"-C", dir, "config"}, args...)...) }

	refused := func(want string, args ...string) {
		t.Helper()

		if r := config(args...); r.err == nil || !strings.Contains(r.err.Error(), want) {
			t.Errorf("config %q: %v\n%s\nwant %q", args, r.err, r.combined, want)
		}
	}

	refused("run `f10 init` first", "set", "traces", "on")
	put("---\ntraces: off # quiet\n---\n# demo\n")

	if out := config("set", "traces", "on").must(t); !strings.HasPrefix(out, "traces: off -> on\nwrote ") {
		t.Errorf("set printed %q", out)
	}

	if out := config("get", "traces").must(t); out != "on\n" {
		t.Errorf("get printed %q", out)
	}

	if out := config("unset", "traces").must(t); !strings.Contains(out, "traces: on -> not set\n") ||
		!strings.Contains(out, "now off, default\n") {
		t.Errorf("unset printed %q", out)
	}

	config("set", "--global", "agents.review", "opus").must(t)

	// flags may come after the key as well
	if out := config("get", "agents.review", "--global").must(t); out != "opus\n" {
		t.Errorf("get --global printed %q", out)
	}

	if out := config("get", "agents").must(t); out != "agents.review: opus\n" {
		t.Errorf("a map printed %q", out)
	}

	if out, errOut, err := config("get", "merge_method").streams(); err != nil || out != "" ||
		!strings.Contains(errOut, "merge_method is not set: the method the repo allows") {
		t.Errorf("nothing set printed %q and %q, %v", out, errOut, err)
	}

	var got struct {
		Value   string `json:"value"`
		Origin  string `json:"origin"`
		Default string `json:"default"`
		Kind    struct {
			Name string `json:"name"`
		} `json:"kind"`
	}

	if err := json.Unmarshal([]byte(config("get", "watch", "--json").must(t)), &got); err != nil ||
		got.Value != "finish" || got.Origin != "default" || got.Default != "finish" || got.Kind.Name != "choice" {
		t.Errorf("get --json = %+v, %v", got, err)
	}

	refused("--yes to agree", "set", "watch_ci", "on")
	config("set", "watch_ci", "on", "--yes").must(t)

	refused("leave out --global", "set", "watch", "off", "--global")
	refused("near it: merge_method", "set", "mergemethod", "squash")
	refused("takes a key and a value", "set", "flows.default", "plan", "pr")
	refused("takes one key", "get")
	refused("only verify", "nosuch")

	put("---\nwatch: maybe\n---\n")
	refused("has a mistake in it already", "set", "traces", "on")

	// reading still works, since that is how the mistake is found
	if out := config("get", "watch").must(t); out != "maybe\n" {
		t.Errorf("get on a broken file printed %q", out)
	}
}
