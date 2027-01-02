package dashboard

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()

	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func problem(r *Resolved, part string) bool {
	return slices.ContainsFunc(r.Problems, func(p string) bool { return strings.Contains(p, part) })
}

// With nothing declared every page has its default blocks and no template,
// and nothing is a problem.
func TestResolveDefaults(t *testing.T) {
	t.Parallel()

	r := Resolve(Decl{}, nil)
	if len(r.Problems) != 0 || len(r.Colors) != 0 || r.Logo != "" || len(r.Pages) != len(Pages) {
		t.Fatalf("resolved = %+v", r)
	}

	for i, p := range r.Pages {
		if !slices.Equal(p.Blocks, Pages[i].Default) || !slices.Equal(p.Catalog, Pages[i].Blocks) || p.Template != "" ||
			p.Declared {
			t.Errorf("page %s = %+v", p.Name, p)
		}
	}
}

// A full declaration resolves, and a file in a later layer wins over the
// same name in an earlier one while the earlier layer's other files stay.
func TestResolveLayers(t *testing.T) {
	t.Parallel()

	main, worktree := t.TempDir(), t.TempDir()
	write(t, main, "logo.svg", "<svg/>")
	write(t, main, "day.html", "main")
	write(t, main, "fonts/body.woff2", "font")
	write(t, worktree, "day.html", "worktree")

	r := Resolve(Decl{
		Theme: ThemeDecl{
			Colors: map[string]string{"accent": "#0055aa", "bg": "rgb(250 250 250)"},
			Dark:   map[string]string{"accent": "hsl(210 80% 60%)"},
			Fonts:  map[string]string{"body": "fonts/body.woff2"},
			Logo:   "logo.svg",
		},
		Pages: map[string]PageDecl{"now": {Blocks: []string{"cards", "timeline"}, Template: "day.html"}},
	}, []string{worktree, main})

	if len(r.Problems) != 0 {
		t.Fatalf("problems = %q", r.Problems)
	}

	if r.Colors["accent"] != "#0055aa" || r.Dark["accent"] == "" || r.Fonts["body"] != "fonts/body.woff2" ||
		r.Logo != "logo.svg" {
		t.Errorf("theme = %+v", r)
	}

	day := r.Pages[1]
	if day.Name != "now" || !slices.Equal(day.Blocks, []string{"cards", "timeline"}) || day.Template != "day.html" {
		t.Errorf("day = %+v", day)
	}

	f, err := r.File("day.html")
	if err != nil || filepath.Dir(f.Path) != mustReal(t, worktree) || !strings.HasPrefix(f.Type, "text/html") {
		t.Errorf("day.html = %+v, %v, want the later layer's", f, err)
	}

	if f, err := r.File("logo.svg"); err != nil || filepath.Dir(f.Path) != mustReal(t, main) {
		t.Errorf("logo.svg = %+v, %v, want the earlier layer's", f, err)
	}
}

// A project that renamed the key and left its files in the old directory keeps
// the built-in look, with each file listed as missing.
func TestResolveFilesLeftInTheOldDirectory(t *testing.T) {
	t.Parallel()

	instructions := t.TempDir()
	write(t, filepath.Join(instructions, "dashboard"), "logo.svg", "<svg/>")
	write(t, filepath.Join(instructions, "dashboard"), "day.html", "day")

	r := Resolve(Decl{
		Theme: ThemeDecl{Logo: "logo.svg"},
		Pages: map[string]PageDecl{"now": {Template: "day.html"}},
	}, []string{filepath.Join(instructions, Dir)})

	if len(r.Problems) != 2 || r.Logo != "" || r.Pages[1].Template != "" {
		t.Errorf("problems = %q, logo = %q, day = %+v", r.Problems, r.Logo, r.Pages[1])
	}
}

func mustReal(t *testing.T, dir string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}

	return resolved
}

// A wrong value or file is a problem and its key falls back to the
// built-in default; the rest of the declaration still resolves.
func TestResolveProblems(t *testing.T) {
	t.Parallel()

	dir, outside := t.TempDir(), t.TempDir()
	write(t, dir, "notes.txt", "x")
	write(t, dir, "logo.html", "x")
	write(t, dir, "big.svg", strings.Repeat("x", MaxFile+1))
	write(t, outside, "secret.svg", "x")

	if err := os.Symlink(filepath.Join(outside, "secret.svg"), filepath.Join(dir, "link.svg")); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		decl Decl
		want string
	}{
		"colour grammar": {Decl{Theme: ThemeDecl{Colors: map[string]string{"accent": "red; background: url(//x)"}}}, "web.theme.colors.accent"},
		"colour name":    {Decl{Theme: ThemeDecl{Dark: map[string]string{"bg": "black"}}}, "web.theme.dark.bg"},
		"missing":        {Decl{Theme: ThemeDecl{Logo: "gone.svg"}}, "web.theme.logo: gone.svg"},
		"absolute":       {Decl{Theme: ThemeDecl{Logo: "/etc/passwd.svg"}}, "not a path inside"},
		"leaves":         {Decl{Theme: ThemeDecl{Logo: "../x.svg"}}, "not a path inside"},
		"symlink out":    {Decl{Theme: ThemeDecl{Logo: "link.svg"}}, "leads outside"},
		"too large":      {Decl{Theme: ThemeDecl{Logo: "big.svg"}}, "over the"},
		"wrong kind":     {Decl{Theme: ThemeDecl{Logo: "logo.html"}}, "is not an image"},
		"unserved kind":  {Decl{Theme: ThemeDecl{Fonts: map[string]string{"body": "notes.txt"}}}, "not a kind of file"},
		"template":       {Decl{Pages: map[string]PageDecl{"now": {Template: "gone.html"}}}, "web.pages.now.template"},
		"on a stripe":    {Decl{Theme: ThemeDecl{Colors: map[string]string{"stripe": "#333333"}}}, "text on stripe has a contrast"},
		"on the frame":   {Decl{Theme: ThemeDecl{Dark: map[string]string{"frame-text": "#222222"}}}, "frame-text on frame has a contrast"},
		"contrast":       {Decl{Theme: ThemeDecl{Colors: map[string]string{"text": "#eeeeee"}}}, "text on bg has a contrast"},
	} {
		r := Resolve(c.decl, []string{dir})
		if !problem(r, c.want) {
			t.Errorf("%s: problems = %q, want one with %q", name, r.Problems, c.want)
		}

		if r.Logo != "" || len(r.Fonts) != 0 || r.Pages[1].Template != "" || r.Colors["accent"] != "" ||
			r.Dark["bg"] != "" {
			t.Errorf("%s: a wrong value was kept: %+v", name, r)
		}
	}

	// a declared pair that reads well is no problem, and a non-hex one is not measured
	fine := Resolve(
		Decl{Theme: ThemeDecl{Colors: map[string]string{"text": "#111111", "accent": "hsl(30 80% 40%)"}}},
		nil,
	)
	if len(fine.Problems) != 0 {
		t.Errorf("problems = %q", fine.Problems)
	}
}

// A theme of the names that came before the design is measured on what it
// declares alone, since the client fits the rest to it.
func TestAnOlderThemeHasNoFalseProblem(t *testing.T) {
	t.Parallel()

	for name, colors := range map[string]map[string]string{
		"a dark ground":   {"bg": "#101418", "surface": "#181d22", "text": "#eeeeee"},
		"an accent alone": {"accent": "#0b5cad"},
	} {
		d := Decl{Theme: ThemeDecl{Colors: colors}}
		if bad := d.Check(); len(bad) != 0 {
			t.Errorf("%s is refused: %q", name, bad)
		}

		if r := Resolve(d, nil); len(r.Problems) != 0 {
			t.Errorf("%s: problems = %q", name, r.Problems)
		}
	}
}

// The defaults a declared colour is measured against are the design's own.
func TestDefaultsMatchTheDesign(t *testing.T) {
	t.Parallel()

	css, err := os.ReadFile("../../../docs/design-system/tokens.css")
	if err != nil {
		t.Fatal(err)
	}

	blocks := regexp.MustCompile(`(?s)\[data-theme="(?:light|dark)"\] \{(.*?)\n\}`).
		FindAllStringSubmatch(string(css), 2)
	if len(blocks) != 2 {
		t.Fatalf("found %d sets of colours, want the light and the dark", len(blocks))
	}

	for i, defaults := range []map[string]string{lightDefaults, darkDefaults} {
		for _, token := range Tokens {
			m := regexp.MustCompile(`--` + regexp.QuoteMeta(token) + `: (#[0-9a-f]+);`).FindStringSubmatch(blocks[i][1])
			if len(m) != 2 || m[1] != defaults[token] {
				t.Errorf("block %d: --%s = %v, the package says %s", i, token, m, defaults[token])
			}
		}
	}
}

// A block that went away is still a name a project may write. The layout
// loads, and the block draws nothing and is named once. A page left with
// no block shows its default ones.
func TestAGoneBlockIsKnownAndNotDrawn(t *testing.T) {
	t.Parallel()

	d := Decl{Pages: map[string]PageDecl{
		"home": {Blocks: []string{"mine", "runs"}},
		"now":  {Blocks: []string{"runs"}},
	}}

	if bad := d.Check(); len(bad) != 0 {
		t.Fatalf("a layout naming the gone block is refused: %q", bad)
	}

	r := Resolve(d, nil)

	if len(r.Problems) != 2 || !strings.Contains(r.Problems[0], `the "runs" block is gone`) {
		t.Errorf("problems = %q, want one line per page", r.Problems)
	}

	if home := r.Pages[0]; !slices.Equal(home.Blocks, []string{"mine"}) || slices.Contains(home.Catalog, "runs") {
		t.Errorf("home = %+v", home)
	}

	if day := r.Pages[1]; !slices.Equal(
		day.Blocks,
		[]string{"timeline", "cards", "moved", "candidates", "apps", "finished"},
	) ||
		day.Declared ||
		!r.Pages[0].Declared {
		t.Errorf("a day naming only the gone block = %+v, want its default blocks", day)
	}

	if bad := (Decl{Pages: map[string]PageDecl{"home": {Blocks: []string{"nope"}}}}).Check(); len(bad) != 1 {
		t.Errorf("an unknown block: %q", bad)
	}
}

// The page of Now was the Day's. A layout under the old name still shapes it,
// also where one layer has the old name and the other the new one.
func TestTheDaysNameStillShapesNow(t *testing.T) {
	t.Parallel()

	main := Decl{Pages: map[string]PageDecl{"day": {Blocks: []string{"timeline", "cards"}, Template: "day.html"}}}
	worktree := Decl{Pages: map[string]PageDecl{"now": {Blocks: []string{"cards"}}}}

	for name, layers := range map[string][]Decl{"the old name alone": {main}, "both, a layer each": {main, worktree}} {
		var (
			d   Decl
			set []string
		)

		for _, l := range layers {
			if bad := l.Check(); len(bad) != 0 {
				t.Fatalf("%s: refused: %q", name, bad)
			}

			Merge(&d, l, func(key string) { set = append(set, key) })
		}

		want := layers[len(layers)-1].Pages["now"].Blocks
		if want == nil {
			want = main.Pages["day"].Blocks
		}

		page := d.Pages["now"]
		if len(d.Pages) != 1 || page.Template != "day.html" || !slices.Equal(page.Blocks, want) {
			t.Errorf("%s: pages = %+v", name, d.Pages)
		}

		if !slices.Contains(set, "web.pages.now.blocks") {
			t.Errorf("%s: keys set = %q", name, set)
		}
	}

	both := Decl{Pages: map[string]PageDecl{"day": {}, "now": {}}}
	if bad := both.Check(); len(bad) != 1 || !strings.Contains(bad[0], `"day" is the older name of "now"`) {
		t.Errorf("both names in one layer: %q", bad)
	}
}
