package yamledit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func node(t testing.TB, text string) *yaml.Node {
	t.Helper()

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}

	return doc.Content[0]
}

const sample = `# what this project is
visibility: stealth # nobody is told
tracker:
  kind: github
  title: "{id}: {title}" # é, quoted

flows:
  # the usual way
  default: plan implement pr
  local: [implement, commit]
agents: { default: opus, review: 'claude:opus' }
верс: x
`

const steps = "l:\n  - plan\n  # the work\n  # itself\n  - build # long\n  - pr # opens it\n" +
	"  - judge\n  # again\n  - pr\nm: x\n"

func TestSet(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, in, path, value, want string
	}{
		{"a word", "a: x # why\nb: y\n", "a", "z", "a: z # why\nb: y\n"},
		{"on stays bare", "a: off\n", "a", "'on'", "a: on\n"},
		{"a time is quoted", "a: x\n", "a", "'05:00'", "a: \"05:00\"\n"},
		{"a number stays bare", "a: 1\n", "a", "3000", "a: 3000\n"},
		{"quotes are kept", "a: 'x'\n", "a", "it's", "a: 'it''s'\n"},
		{"double quotes are kept", "a: \"{x}: y\" # c\n", "a", "'{z}: y'", "a: \"{z}: y\" # c\n"},
		{"plain that would misread", "a: x\n", "a", "'b: c # d'", "a: \"b: c # d\"\n"},
		{"a new key", "a: x\n", "b", "y", "a: x\nb: y\n"},
		{"a new key with no last line break", "a: x", "b", "y", "a: x\nb: y\n"},
		{"in an empty block", "", "a.b", "y", "a:\n  b: y\n"},
		{"under a comment alone", "# c\n", "a", "y", "# c\na: y\n"},
		{"in a nested map", "m:\n    a: x\n# next\nn: y\n", "m.b", "z", "m:\n    a: x\n    b: z\n# next\nn: y\n"},
		{"a map that is missing", "m:\n    a: x\n", "n.b", "z", "m:\n    a: x\nn:\n    b: z\n"},
		{"in brackets", "m: {a: x} # c\n", "m.b", "z", "m: {a: x, b: z} # c\n"},
		{"in brackets with spaces", "m: { a: x }\n", "m.b", "z", "m: { a: x, b: z }\n"},
		{"in empty brackets", "m: {}\n", "m.b", "z", "m: {b: z}\n"},
		{"changed in brackets", "m: {a: x, b: y}\n", "m.a", "z", "m: {a: z, b: y}\n"},
		{"ci? is quoted in brackets", "m: {a: x}\n", "m.b", "'review:ci?'", "m: {a: x, b: \"review:ci?\"}\n"},
		{"a key with a dot", "agents: {a: x}\n", "agents.plan/bug", "z", "agents: {a: x, plan.bug: z}\n"},
		{"over nothing", "a: # c\nb: y\n", "a", "x", "a: x # c\nb: y\n"},
		{"a key under nothing", "a:\nb: y\n", "a.k", "x", "a: {k: x}\nb: y\n"},
		{"after non-ASCII", "é: {ü: ö, a: x}\n", "é.a", "z", "é: {ü: ö, a: z}\n"},
		{"a map becomes a word", "s: # c\n  a: x\n  b: y\nt: z\n", "s", "'off'", "s: off # c\nt: z\n"},
		{"a word becomes a map", "s: off\n", "s", "{a: x}", "s: {a: x}\n"},
		{
			"a map part by part", "s:\n  # one\n  a: x\n  b: y # two\n  c: w\n", "s", "{a: z, b: y, d: v}",
			"s:\n  # one\n  a: z\n  b: y # two\n  d: v\n",
		},
		{"a map with no key kept", "s:\n  a: x\nt: y\n", "s", "{b: z, c: w}", "s:\n  b: z\n  c: w\nt: y\n"},
		{
			"a list part by part", "l:\n  - a # one\n  - b\n  - c # three\nm: x\n", "l", "[a, z, y, c]",
			"l:\n  - a # one\n  - z\n  - y\n  - c # three\nm: x\n",
		},
		{"an item at the end", "l:\n- a\n# c\nm: x\n", "l", "[a, b]", "l:\n- a\n- b\n# c\nm: x\n"},
		{"an item at the start", "l:\n- a\nm: x\n", "l", "[b, a]", "l:\n- b\n- a\nm: x\n"},
		{"an item gone", "l:\n- a\n- b\nm: x\n", "l", "[a]", "l:\n- a\nm: x\n"},
		{"a list of maps", "l:\n  - run: a\n    paths: [x]\n  - run: b\n", "l", "[{run: c}, {run: b}]", "l:\n  - run: c\n  - run: b\n"},
		{
			"an item keeps its comments", "l:\n  - run: a # fast\n    # why\n    paths: [x]\n", "l", "[{run: a, paths: [x, z]}]",
			"l:\n  - run: a # fast\n    # why\n    paths: [x, z]\n",
		},
		{"an item's own comment", "l:\n  - a # one\n  - b # two\n", "l", "[a, z]", "l:\n  - a # one\n  - z # two\n"},
		{"the last keys in brackets", "m: {a: x, b: y, c: z}\n", "m", "{a: x}", "m: {a: x}\n"},
		{"the first keys in brackets", "m: {a: x, b: y, c: z}\n", "m", "{c: z}", "m: {c: z}\n"},
		{"last keys for another", "m: {a: x, b: y, c: z}\n", "m", "{a: x, d: w}", "m: {a: x, d: w}\n"},
		{"a name in another case", "g: {Work: a}\n", "g.work", "b", "g: {Work: a, work: b}\n"},
		{
			"another key alone", "m:\n  # above\n  a: x # beside\nn: y\n", "m", "{b: z}",
			"m:\n  # above\n  b: z\nn: y\n",
		},
		{"other keys", "m:\n  a: x # c\n  # d\n  e: y\n", "m", "{b: z}", "m:\n  # d\n  b: z\n"},
		{"keys gone around a comment", "m:\n  a: x\n  b: y # b\n  # d\n  c: z\n", "m", "{a: x}", "m:\n  a: x\n  # d\n"},
		{"another key with no last line break", "m:\n  a: x", "m", "{b: z}", "m:\n  b: z\n"},
		{
			"an item earlier", steps, "l", "[plan, pr, build, judge, pr]",
			"l:\n  - plan\n  - pr # opens it\n  # the work\n  # itself\n  - build # long\n  - judge\n  # again\n  - pr\nm: x\n",
		},
		{
			"an item last", steps, "l", "[plan, pr, judge, pr, build]",
			"l:\n  - plan\n  - pr # opens it\n  - judge\n  # again\n  - pr\n  # the work\n  # itself\n  - build # long\nm: x\n",
		},
		{
			"an item gone between others", steps, "l", "[plan, pr, judge, pr]",
			"l:\n  - plan\n  # the work\n  # itself\n  - pr # opens it\n  - judge\n  # again\n  - pr\nm: x\n",
		},
		{
			"an item put between others", steps, "l", "[plan, build, pr, clean, judge, pr]",
			"l:\n  - plan\n  # the work\n  # itself\n  - build # long\n  - pr # opens it\n  - clean\n  - judge\n  # again\n  - pr\nm: x\n",
		},
		{
			"one gone and one new elsewhere", "l:\n  - a\n  - b # two\n  - c\n", "l", "[a, c, d]",
			"l:\n  - a\n  - c\n  - d\n",
		},
		{"moved with no last line break", "l:\n- a\n- b # two", "l", "[b, a]", "l:\n- b # two\n- a\n"},
		{"moved, CRLF", "l:\r\n- a # one\r\n- b\r\n", "l", "[b, a]", "l:\r\n- b\r\n- a # one\r\n"},
		{"a list emptied", "l:\n  - a\nm: x\n", "l", "[]", "l: []\nm: x\n"},
		{"a list in brackets", "l: [a, b] # c\n", "l", "[a, 'x, y']", "l: [a, \"x, y\"] # c\n"},
		{"a folded text", "a: >-\n  one\n  two\n\n# c\nb: y\n", "a", "z", "a: z\n\n# c\nb: y\n"},
		{"CRLF", "a: x\r\nm:\r\n  b: y\r\n", "m.c", "z", "a: x\r\nm:\r\n  b: y\r\n  c: z\r\n"},
		{"CRLF, a word", "a: x\r\nb: y\r\n", "a", "z", "a: z\r\nb: y\r\n"},
		{"brackets over lines", "m: {\n  a: x, # c\n  b: y\n}\n", "m.c", "z", "m: {\n  a: x, # c\n  b: y, c: z\n}\n"},
	} {
		got, err := Set([]byte(c.in), split(c.path), node(t, c.value))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %q, %v\nwant %q", c.name, got, err, c.want)
		}
	}
}

// split takes a path as `a.b`, a slash standing for a dot inside a key.
func split(path string) []string {
	parts := strings.Split(path, ".")
	for i := range parts {
		parts[i] = strings.ReplaceAll(parts[i], "/", ".")
	}

	return parts
}

func TestUnset(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, in, path, want string }{
		{"a line and its comment", "# up\na: x # why\nb: y\n", "a", "# up\nb: y\n"},
		{"the last key", "a: x\nb: y\n", "b", "a: x\n"},
		{"the only key", "a: x\n", "a", ""},
		{"nothing there", "a: x\n", "b", "a: x\n"},
		{"in a map", "m:\n  a: x\n  b: y\nn: z\n", "m.a", "m:\n  b: y\nn: z\n"},
		{"a map left empty", "m:\n  k:\n    a: x\nn: z\n", "m.k.a", "n: z\n"},
		{"first in brackets", "m: {a: x, b: y}\n", "m.a", "m: {b: y}\n"},
		{"last in brackets", "m: { a: x, b: y }\n", "m.b", "m: { a: x }\n"},
		{"brackets left empty", "m: {a: x}\nn: z\n", "m.a", "n: z\n"},
		{"a map whole", "m:\n  a: x\n\n  b: y\n# c\nn: z\n", "m", "# c\nn: z\n"},
		{"a literal text", "a: |\n  one\n\n  two\nb: y\n", "a", "b: y\n"},
		{"CRLF", "a: x\r\nb: y\r\n", "a", "b: y\r\n"},
		{"a name in another case", "g: {Docs: a}\n", "g.DOCS", "g: {Docs: a}\n"},
		{"no value", "a:\nb: y\n", "a", "b: y\n"},
	} {
		got, err := Unset([]byte(c.in), split(c.path))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %q, %v\nwant %q", c.name, got, err, c.want)
		}
	}
}

func TestRename(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, in, path, to, want string }{
		{"a line with comments", "m:\n  # up\n  a: x # why\n  b: y\n", "m.a", "c", "m:\n  # up\n  c: x # why\n  b: y\n"},
		{"over a list", "m:\n  a:\n    - x # one\n", "m.a", "c", "m:\n  c:\n    - x # one\n"},
		{"in brackets", "m: { a: x, b: y } # c\n", "m.b", "c", "m: { a: x, c: y } # c\n"},
		{"in quotes", "m:\n  'a': x\n", "m.a", "c", "m:\n  'c': x\n"},
		{"CRLF", "m:\r\n  a: x\r\n", "m.a", "c", "m:\r\n  c: x\r\n"},
	} {
		got, err := Rename([]byte(c.in), split(c.path), c.to)
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %q, %v\nwant %q", c.name, got, err, c.want)
		}
	}

	for _, c := range [][2]string{{"m: {a: x, b: y}\n", "m.a"}, {"m: {c: x}\n", "m.a"}, {"a: x\n", "m.a"}, {"m: &x {a: y}\nn: *x\n", "m.a"}} {
		if got, err := Rename([]byte(c[0]), split(c[1]), "b"); err == nil {
			t.Errorf("%s in %q was renamed: %q", c[1], c[0], got)
		}
	}
}

func TestCommentAbove(t *testing.T) {
	t.Parallel()

	in := []byte("m:\n  # one\n  # two\n  a: x\n  b: y\n# n\nn: {c: z}\n")
	for path, want := range map[string]string{"m.a": "one two", "m.b": "", "n": "n", "n.c": "", "q": ""} {
		if got := strings.Join(CommentAbove(in, split(path)), " "); got != want {
			t.Errorf("above %s: %q, want %q", path, got, want)
		}
	}
}

// A map with no style of its own gets a line per key.
func TestSetABlock(t *testing.T) {
	t.Parallel()

	value := node(t, "{command: bin/dev, env: {A: b}}")
	value.Style = 0

	got, err := Set([]byte("s:\n    web: x\n"), []string{"s", "new"}, value)
	if want := "s:\n    web: x\n    new:\n        command: bin/dev\n        env: {A: b}\n"; err != nil ||
		string(got) != want {
		t.Errorf("got %q, %v\nwant %q", got, err, want)
	}
}

// What cannot be edited in place is refused, never damaged.
func TestRefused(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, in, path string }{
		{"an anchor", "a: &x {b: c}\nd: *x\n", "a.b"},
		{"an alias", "a: &x b\nd: *x\n", "d"},
		{"a plain text over lines", "a: one\n  two\nb: y\n", "a"},
		{"a tag", "a: !!str x\n", "a"},
	} {
		if got, err := Set([]byte(c.in), split(c.path), node(t, "z")); !errors.Is(err, ErrLayout) || got != nil {
			t.Errorf("%s: got %q, %v", c.name, got, err)
		}
	}

	// a comment that writing the value anew would lose
	for in, value := range map[string]string{
		"a: [\n  b, # c\n  d,\n]\n": "[b]", "a: {\n  b: x, # c\n  e: y\n}\n": "{d: x}",
	} {
		if got, err := Set([]byte(in), []string{"a"}, node(t, value)); !errors.Is(err, ErrLayout) || got != nil {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}

	if _, err := Set([]byte("a: x\n"), []string{"a", "b"}, node(t, "z")); err == nil {
		t.Error("a key under a word was set")
	}

	if _, err := Set([]byte("- a\n"), []string{"a"}, node(t, "z")); err == nil {
		t.Error("a list was taken for a map")
	}
}

// A chain of edits on a file a person wrote ends where it began.
func TestThereAndBack(t *testing.T) {
	t.Parallel()

	for path, value := range map[string]string{
		"visibility": "public", "tracker.kind": "gitlab", "tracker.title": "'x: y'", "tracker.dir": "tasks",
		"flows.default": "plan pr", "flows.local": "[implement]", "agents.review": "high", "agents.x": "opus",
		"верс": "y", "watch": "'off'",
	} {
		root, err := Parse([]byte(sample))
		if err != nil {
			t.Fatal(err)
		}

		old := Lookup(root, split(path))

		out, err := Set([]byte(sample), split(path), node(t, value))
		if err != nil {
			t.Errorf("%s: %v", path, err)

			continue
		}

		if old == nil {
			out, err = Unset(out, split(path))
		} else {
			out, err = Set(out, split(path), old)
		}

		if err != nil || string(out) != sample {
			t.Errorf("%s: back to %q, %v", path, out, err)
		}
	}
}

// Whatever the text, an edit either fails with nothing written or keeps
// every comment line and gives exactly the tree it should.
func FuzzSet(f *testing.F) {
	for _, s := range []string{
		sample, "a: x", "a: {b: [c, {d: e}]} # f\n", "a:\n- b\n-  c: d\n   e: f\n", "a: |\n  x\nb: 'y'\r\n",
		"? a\n: b\n", "a: &x y\nb: *x\n", "{a: b,\n c: d}\n", "a: \"x\\\"y\"\n",
	} {
		f.Add(s, "a", "b", "v # w")
	}

	f.Fuzz(func(t *testing.T, in, k1, k2, text string) {
		if k1 == "" || k2 == "" || strings.ContainsAny(k1+k2, "\n\r") {
			return
		}

		value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text}

		for _, path := range [][]string{{k1}, {k1, k2}} {
			root, err := Parse([]byte(in))
			if err != nil {
				return
			}

			out, err := Set([]byte(in), path, value)
			if err != nil {
				if out != nil {
					t.Errorf("an error came with %q", out)
				}

				continue
			}

			got, err := Parse(out)
			if err != nil || !Equal(got, withValue(root, path, value)) {
				t.Errorf("set %q in %q gave %q, %v", path, in, out, err)
			}
		}
	})
}

// However the items of a list are moved, dropped and added, the comment
// beside one stays beside it, and no comment line is lost.
func FuzzReorder(f *testing.F) {
	f.Add([]byte{3, 1, 0, 2})
	f.Add([]byte{0, 9, 1, 1, 3})
	f.Add([]byte{2, 8, 0})

	names := []string{"a", "b", "c", "d", "a"}

	var text strings.Builder

	text.WriteString("l:\n")

	for i, name := range names {
		fmt.Fprintf(&text, "  # over %s%d\n  - %s # by %s\n", name, i, name, name)
	}

	text.WriteString("# after\nm: x\n")

	in := text.String()

	f.Fuzz(func(t *testing.T, order []byte) {
		if len(order) == 0 || len(order) > 12 {
			return
		}

		value := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}

		for _, b := range order {
			value.Content = append(value.Content, &yaml.Node{
				Kind: yaml.ScalarNode, Tag: "!!str", Value: string(rune('a' + b%10)),
			})
		}

		out, err := Set([]byte(in), []string{"l"}, value)
		if err != nil {
			t.Fatal(err)
		}

		for i, name := range names {
			if line := "# over " + name + string(rune('0'+i)); !strings.Contains(string(out), line) {
				t.Errorf("%q lost %q", out, line)
			}
		}

		// an item written over another keeps its comment, so only one that
		// was in the list before is looked at
		for line := range strings.SplitSeq(string(out), "\n") {
			item, comment, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "- "), " # by ")
			if ok && item != comment && slices.Contains(names, item) && count(order, item) <= count2(names, item) {
				t.Errorf("%q stands beside %q in %q", comment, item, out)
			}
		}
	})
}

func count(order []byte, name string) int {
	n := 0

	for _, b := range order {
		if string(rune('a'+b%10)) == name {
			n++
		}
	}

	return n
}

func count2(names []string, name string) int {
	n := 0

	for _, have := range names {
		if have == name {
			n++
		}
	}

	return n
}
