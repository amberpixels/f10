package projectname

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const home = "/home/me"

func TestForms(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		id, dir string
		want    []string // without the last form, which ends in a hash
	}{
		"a repository":            {"github.com/acme/widgets", "/code/other", []string{"widgets", "acme-widgets"}},
		"GitLab groups":           {"gitlab.com/acme/backend/widgets", "/w", []string{"widgets", "acme-backend-widgets"}},
		"dots and capitals":       {"github.com/Acme/Next.js", "/w", []string{"next-js", "acme-next-js"}},
		"a word of the app":       {"github.com/acme/design", "/w", []string{"acme-design"}},
		"an old address's word":   {"github.com/acme/Now", "/w", []string{"acme-now"}},
		"no remote":               {"/code/widgets", "/code/widgets", []string{"widgets", "code-widgets"}},
		"a remote that is a path": {"/srv/git/x.git", "/code/widgets", []string{"widgets", "code-widgets"}},
		"a relative remote":       {"../x.git", "/code/widgets", []string{"widgets", "code-widgets"}},
		"right under the home":    {home + "/widgets", home + "/widgets", []string{"widgets"}},
		"the home folder itself":  {home, home, nil},
		"a word taken later":      {"github.com/acme/apps", "/w", []string{"acme-apps"}},
		"right under the root":    {"/widgets", "/widgets", []string{"widgets"}},
		"a space":                 {"/code/my app", "/code/my app", []string{"my-app", "code-my-app"}},
		"no letter at all":        {"/code/...x/..!", "/code/x/!!", []string{"unnamed", "x-unnamed"}},
	} {
		got := Forms(Project{ID: c.id, Dir: c.dir}, home)

		last := got[len(got)-1]
		if !slices.Equal(got[:len(got)-1], c.want) {
			t.Errorf("%s: forms = %v, want %v and one with a hash", name, got, c.want)
		}

		if !regexp.MustCompile(`-[0-9a-f]{6}$`).MatchString(last) || strings.HasPrefix(last, "me-") {
			t.Errorf("%s: last form %q", name, last)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()

	acme := Project{"github.com/acme/widgets", "/a/widgets"}
	north := Project{"github.com/north/widgets", "/n/widgets"}
	clone := Project{"github.com/acme/widgets", "/b/widgets"}
	lab := Project{"gitlab.com/acme/widgets", "/l/widgets"}
	joined := Project{"github.com/north/acme-widgets", "/n/acme-widgets"}

	names := func(ps ...Project) []string {
		m := Names(ps, home)
		if len(slices.Compact(slices.Sorted(maps.Values(m)))) != len(ps) {
			t.Errorf("two projects share a name: %v", m)
		}

		out := make([]string, len(ps))
		for i, p := range ps {
			out[i] = m[p.Dir]
			if got := Match(ps, home, out[i]); len(got) != 1 || got[0] != p {
				t.Errorf("%s finds %v, want %v", out[i], got, p)
			}
		}

		return out
	}

	if got := names(acme); got[0] != "widgets" {
		t.Errorf("alone = %v", got)
	}

	if got := names(acme, north); !slices.Equal(got, []string{"acme-widgets", "north-widgets"}) {
		t.Errorf("two owners = %v", got)
	}

	// one owner cannot tell them apart, and both keep their own
	for _, other := range []Project{clone, lab} {
		for _, n := range names(acme, other) {
			if !strings.HasPrefix(n, "acme-widgets-") {
				t.Errorf("%v beside acme = %s", other, n)
			}
		}
	}

	// a repository named as another's longer form
	if got := names(acme, joined); !slices.Equal(got, []string{"widgets", "north-acme-widgets"}) {
		t.Errorf("a longer form taken = %v", got)
	}

	// the bare name asks while the clash lasts, and the longer one outlives it
	if got := Match([]Project{acme, north}, home, "Widgets"); len(got) != 2 {
		t.Errorf("a shared name finds %v", got)
	}

	if got := Match([]Project{acme}, home, "acme-widgets"); len(got) != 1 {
		t.Errorf("a longer form with no clash finds %v", got)
	}

	if got := Match([]Project{{"github.com/acme/design", "/d"}}, home, "design"); got != nil {
		t.Errorf("a word of the app finds %v", got)
	}

	// a word the app took later is no name any more, and its saved links still work
	apps, own := Project{"github.com/acme/apps", "/apps"}, Project{home, home}
	if got := names(apps, own); got[0] != "acme-apps" || !strings.HasPrefix(got[1], "home-") {
		t.Errorf("names = %v", got)
	}

	for word, want := range map[string]Project{"apps": apps, "home": own} {
		if got := Match([]Project{apps, own}, home, word); !slices.Equal(got, []Project{want}) {
			t.Errorf("%s finds %v, want %v", word, got, want)
		}
	}
}

func TestStoreKeepsWhatWasNamed(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	a, b := Project{
		"github.com/acme/a",
		filepath.Join(root, "a"),
	}, Project{
		"github.com/acme/b",
		filepath.Join(root, "b"),
	}

	for _, p := range []Project{a, b} {
		if err := os.Mkdir(p.Dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := (&Store{Dir: root}).With(b, a); err != nil {
		t.Fatal(err)
	}

	// another daemon
	s := &Store{Dir: root}
	if got, err := s.With(); err != nil || !slices.Equal(got, []Project{a, b}) {
		t.Fatalf("kept %v, %v", got, err)
	}

	if err := os.Remove(a.Dir); err != nil {
		t.Fatal(err)
	}

	if got, err := s.With(); err != nil || !slices.Equal(got, []Project{b}) {
		t.Errorf("with a folder gone = %v, %v", got, err)
	}

	// a file that does not read is an error beside a list that still answers
	if err := os.WriteFile(s.path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := s.With(b); err == nil || !slices.Equal(got, []Project{b}) {
		t.Errorf("with a broken file = %v, %v", got, err)
	}
}
