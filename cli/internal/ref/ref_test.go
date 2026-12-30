package ref

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/branchmeta/branchmetatest"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/seam"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name       string
		prefix     string
		token      string
		wantID     string
		wantNumber string
		wantErr    bool
	}{
		{name: "bare number takes the project prefix", prefix: "GH", token: "22", wantID: "GH-22", wantNumber: "22"},
		{name: "hash prefix is stripped", prefix: "GH", token: "#22", wantID: "GH-22", wantNumber: "22"},
		{name: "declared id passes through", prefix: "ABC", token: "ABC-1042", wantID: "ABC-1042", wantNumber: "1042"},
		{name: "lowercase id is uppercased", prefix: "ABC", token: "abc-1042", wantID: "ABC-1042", wantNumber: "1042"},
		{name: "an explicit prefix beats the project's", prefix: "ABC", token: "GH-7", wantID: "GH-7", wantNumber: "7"},
		{name: "no prefix anywhere leaves the number alone", token: "22", wantID: "22", wantNumber: "22"},
		{
			name:       "an issue url ends in the number",
			prefix:     "GH",
			token:      "https://github.com/amberpixels/f10/issues/22",
			wantID:     "GH-22",
			wantNumber: "22",
		},
		{
			name:       "a gitlab work item url",
			prefix:     "GL",
			token:      "https://gitlab.com/g/p/-/work_items/7",
			wantID:     "GL-7",
			wantNumber: "7",
		},
		{
			name:       "a jira browse url carries its own prefix",
			prefix:     "GH",
			token:      "https://x.atlassian.net/browse/ABC-1042",
			wantID:     "ABC-1042",
			wantNumber: "1042",
		},
		{
			name:       "a url drops its query and fragment",
			prefix:     "GH",
			token:      "https://github.com/a/b/issues/5?x=1#top",
			wantID:     "GH-5",
			wantNumber: "5",
		},
		{
			name:       "a url with a trailing slash",
			prefix:     "GH",
			token:      "https://github.com/a/b/issues/5/",
			wantID:     "GH-5",
			wantNumber: "5",
		},
		{
			name:    "a url ending in prose is not a reference",
			prefix:  "GH",
			token:   "https://github.com/a/b/issues",
			wantErr: true,
		},
		{name: "prose is not a reference", prefix: "GH", token: "the search one", wantErr: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Lookup{Prefix: c.prefix}.parse(c.token, OriginExplicit)
			if c.wantErr {
				if err == nil {
					t.Fatalf("parse(%q) = %+v, want an error", c.token, got)
				}

				return
			}

			if err != nil {
				t.Fatalf("parse(%q): %v", c.token, err)
			}

			if got.ID != c.wantID || got.Number != c.wantNumber {
				t.Errorf("parse(%q) = %q/%q, want %q/%q", c.token, got.ID, got.Number, c.wantID, c.wantNumber)
			}
		})
	}
}

func TestSplitSuffix(t *testing.T) {
	cases := []struct {
		token      string
		wantBase   string
		wantSuffix string
	}{
		{token: "1454-attempt2", wantBase: "1454", wantSuffix: "attempt2"},
		{token: "1454_v2", wantBase: "1454", wantSuffix: "v2"},
		{token: "GH-1-attempt2", wantBase: "GH-1", wantSuffix: "attempt2"},
		{token: "#7-retry", wantBase: "#7", wantSuffix: "retry"},
		{token: "ABC-1042", wantBase: "ABC-1042"},
		{token: "22", wantBase: "22"},
		{token: "https://github.com/a/b/issues/5-x", wantBase: "https://github.com/a/b/issues/5-x"},
		{token: "GH-1-", wantBase: "GH-1-"},
	}

	for _, c := range cases {
		t.Run(c.token, func(t *testing.T) {
			base, suffix := SplitSuffix(c.token)
			if base != c.wantBase || suffix != c.wantSuffix {
				t.Errorf("SplitSuffix(%q) = %q/%q, want %q/%q", c.token, base, suffix, c.wantBase, c.wantSuffix)
			}
		})
	}
}

func TestMatchBranch(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		branch string
		want   string
	}{
		{name: "leading id", prefix: "ABC", branch: "ABC-2049/dark-mode", want: "ABC-2049"},
		{name: "embedded and lowercase", prefix: "ABC", branch: "feature/abc-123-fix-bug", want: "ABC-123"},
		{name: "no separator", prefix: "GH", branch: "gh22-quick", want: "GH-22"},
		{name: "prefix inside a word does not count", prefix: "ABC", branch: "newsABC-12", want: ""},
		{name: "no id in the branch", prefix: "GH", branch: "main", want: ""},
		{name: "no prefix, no match", branch: "ABC-2049/x", want: ""},
		{name: "pr title", prefix: "FT", branch: "FT-49: add standup", want: "FT-49"},
		{name: "bracketed title", prefix: "FT", branch: "[ft-49] add standup", want: "FT-49"},
		{name: "longer number is not a shorter id", prefix: "FT", branch: "Fix FT-490", want: "FT-490"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Match(c.prefix, c.branch); got != c.want {
				t.Errorf("Match(%q, %q) = %q, want %q", c.prefix, c.branch, got, c.want)
			}
		})
	}
}

// The cascade's precedence through the one path a test can drive without a
// checkout: explicit beats everything, the session answers last.
func TestLookupCascade(t *testing.T) {
	dir := t.TempDir()
	state := []byte("v 1\ntask GH-22\nurl https://x\n")

	if err := os.WriteFile(filepath.Join(dir, "sess-1.state"), state, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "sess-1")

	// no branch to find one in: Dir is a temp dir, not a checkout
	r := Lookup{Prefix: "GH", Dir: dir}

	got, err := r.Find(t.Context(), "")
	if err != nil {
		t.Fatalf("Find(\"\"): %v", err)
	}

	if got.ID != "GH-22" || got.Origin != OriginSession {
		t.Errorf("Find(\"\") = %q from %q, want GH-22 from session", got.ID, got.Origin)
	}

	got, err = r.Find(t.Context(), "7")
	if err != nil {
		t.Fatalf("Find(\"7\"): %v", err)
	}

	if got.ID != "GH-7" || got.Origin != OriginExplicit {
		t.Errorf("Find(\"7\") = %q from %q, want GH-7 from explicit", got.ID, got.Origin)
	}
}

func TestLookupExhausted(t *testing.T) {
	t.Setenv("F10_STATE_DIR", t.TempDir())
	t.Setenv("F10_SESSION_ID", "nobody")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")

	_, err := Lookup{Prefix: "GH", Dir: t.TempDir()}.Find(context.Background(), "")
	if !errors.Is(err, ErrNoReference) {
		t.Fatalf("Find with every tier empty = %v, want ErrNoReference", err)
	}
}

// A branch picked up from a PR carries no id: the f10-task link its local
// config holds names the task, ahead of the branch name.
func TestFromBranchReadsTheLink(t *testing.T) {
	answers := map[string]string{"rev-parse --abbrev-ref HEAD": "alice/fix-login"}
	fakeGit(t, answers)

	meta := branchmetatest.Use(t)
	meta.Seed("alice/fix-login", branchmeta.Task, "GH-9")

	r := Lookup{Prefix: "GH", Dir: t.TempDir()}
	if got, _, _ := r.fromBranch(t.Context()); got != "GH-9" {
		t.Errorf("fromBranch with a link = %q, want GH-9", got)
	}

	answers["rev-parse --abbrev-ref HEAD"] = "GH-3/slug"

	if got, members, _ := r.fromBranch(t.Context()); got != "GH-3" || members != nil {
		t.Errorf("fromBranch without a link = %q %v, want GH-3 alone", got, members)
	}
}

func fakeGit(t *testing.T, answers map[string]string) {
	t.Helper()

	seam.Swap(t, &gitx.Exec, func(_ context.Context, _ string, args ...string) (string, error) {
		if out, ok := answers[strings.Join(args, " ")]; ok {
			return out, nil
		}

		return "", &gitx.ExitError{Args: args, Code: 1}
	})
}

// A bundle's branch answers with every member: from its recorded link and
// riders, else from the ids its name spells.
func TestFromBranchReadsTheBundle(t *testing.T) {
	fakeGit(t, map[string]string{"rev-parse --abbrev-ref HEAD": "GH-1+GH-2/slug"})

	meta := branchmetatest.Use(t)
	meta.Seed("GH-1+GH-2/slug", branchmeta.Task, "GH-1")
	meta.Seed("GH-1+GH-2/slug", branchmeta.Riders, "GH-2 GH-5")

	r := Lookup{Prefix: "GH", Dir: t.TempDir()}

	got, err := r.Find(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != "GH-1" || strings.Join(got.Bundle, " ") != "GH-1 GH-2 GH-5" {
		t.Errorf("Find on a linked bundle = %s %v, want GH-1 [GH-1 GH-2 GH-5]", got.ID, got.Bundle)
	}

	if err := branchmeta.Unset(t.Context(), "", "GH-1+GH-2/slug", branchmeta.Task); err != nil {
		t.Fatal(err)
	}

	got, err = r.Find(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != "GH-1" || strings.Join(got.Bundle, " ") != "GH-1 GH-2" {
		t.Errorf("Find on an unlinked bundle = %s %v, want GH-1 [GH-1 GH-2]", got.ID, got.Bundle)
	}
}

// Any member typed alone comes back as itself, carrying the bundle local
// config records it in; Head is the lead every branch lookup uses.
func TestFindResolvesAMemberToItsBundle(t *testing.T) {
	meta := branchmetatest.Use(t)
	meta.Seed("GH-1+GH-2/slug", branchmeta.Riders, "GH-2")
	meta.Seed("GH-1+GH-2/slug", branchmeta.Task, "GH-1")

	r := Lookup{Prefix: "GH", Dir: t.TempDir()}

	for _, token := range []string{"2", "GH-1"} {
		got, err := r.Find(t.Context(), token)
		if err != nil {
			t.Fatal(err)
		}

		if strings.Join(got.Bundle, "+") != "GH-1+GH-2" {
			t.Errorf("Find(%q).Bundle = %v, want [GH-1 GH-2]", token, got.Bundle)
		}

		if head := got.Head(); head.ID != "GH-1" || head.Number != "1" {
			t.Errorf("Find(%q).Head() = %s #%s, want GH-1 #1", token, head.ID, head.Number)
		}
	}

	got, err := r.Find(t.Context(), "3")
	if err != nil {
		t.Fatal(err)
	}

	if got.Bundle != nil || got.Head().ID != "GH-3" || got.Label() != "GH-3" {
		t.Errorf("Find(3) = %+v, want GH-3 alone", got)
	}
}

func TestParseBundle(t *testing.T) {
	r := Lookup{Prefix: "GH"}

	got, err := r.parseBundle("gh-1+#2+3")
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != "GH-1" || got.Label() != "GH-1+GH-2+GH-3" || strings.Join(got.Riders(), " ") != "GH-2 GH-3" {
		t.Errorf("parseBundle = %+v, want GH-1 leading GH-2 and GH-3", got)
	}

	for _, bad := range []string{"GH-1", "GH-1+GH-1", "GH-1+prose", "GH-1+"} {
		if _, err := r.parseBundle(bad); err == nil {
			t.Errorf("parseBundle(%q) took it, want an error", bad)
		}
	}
}

func TestMembers(t *testing.T) {
	cases := map[string]string{
		"ABC-1+ABC-2/slug":    "ABC-1 ABC-2",
		"abc-1+abc-22":        "ABC-1 ABC-22",
		"ABC-1/slug":          "",
		"ABC-1+feature/x":     "",
		"feature/ABC-1+ABC-2": "",
	}

	for branch, want := range cases {
		if got := strings.Join(Members("ABC", branch), " "); got != want {
			t.Errorf("Members(%q) = %q, want %q", branch, got, want)
		}
	}

	if got := Match("ABC", "ABC-1+ABC-2/slug"); got != "ABC-1" {
		t.Errorf("Match on a bundle branch = %q, want the lead ABC-1", got)
	}
}

func TestTypedMembers(t *testing.T) {
	for typed, want := range map[string]string{
		"FT-1":        "FT-1",
		"ft-1_v2":     "FT-1",
		"FT-2+ft-3-x": "FT-2 FT-3",
		"12":          "12",
	} {
		if got := strings.Join(TypedMembers(typed), " "); got != want {
			t.Errorf("TypedMembers(%q) = %q, want %q", typed, got, want)
		}
	}

	if got := TypedLead("ft-2_a+FT-3"); got != "FT-2" {
		t.Errorf("TypedLead = %q", got)
	}
}

func TestIsID(t *testing.T) {
	for word, want := range map[string]bool{
		"ABC-12":      true,
		"12":          true,
		"ABC-12-b":    true,
		"ABC-1+ABC-2": true,
		"-x":          false,
		"plan":        false,
		"":            false,
		"ABC-":        false,
		"fix it":      false,
	} {
		if got := IsID(word); got != want {
			t.Errorf("IsID(%q) = %v, want %v", word, got, want)
		}
	}
}

// Only this project's ids are named: a tracker reads by the number alone, so
// another prefix would find the wrong task.
func TestNamed(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ prefix, text, want string }{
		{"AB", "ab-12", "AB-12"},
		{"AB", " 12 ", "AB-12"},
		{"AB", "#12", "AB-12"},
		{"AB", "AB-t3", "AB-T3"},
		{"AB", "https://github.com/acme/widgets/issues/12", "AB-12"},
		{"AB", "utf-8", ""},
		{"AB", "XY-T3", ""},
		{"AB", "AB-1+AB-2", ""},
		{"AB", "12 monkeys", ""},
		{"AB", "", ""},
		{"", "utf-8", ""},
		{"", "#12", "12"},
	} {
		got, ok := Lookup{Prefix: c.prefix}.Named(c.text)
		if got.ID != c.want || ok != (c.want != "") {
			t.Errorf("Named(%q) with %q = %q, %v, want %q", c.text, c.prefix, got.ID, ok, c.want)
		}
	}
}
