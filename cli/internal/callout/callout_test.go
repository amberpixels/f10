package callout_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/callout"
)

// Whatever the original holds, it reads back unchanged, and a second
// compose from it leaves one callout.
func TestRoundTrip(t *testing.T) {
	t.Parallel()

	fence := "```"

	for name, c := range map[string]struct {
		original string
		quoted   bool // even where a <details> is asked for
	}{
		"short":             {original: "Do it."},
		"long":              {original: strings.Repeat("line\n\n", 20) + "end"},
		"rich":              {original: "![a](https://x/a.png)\n\n- [ ] one\n- [x] [two](https://x)\n\nAfter: FT-1"},
		"nested details":    {original: "<details>\n<summary>log</summary>\n\nx\n\n</details>\n\ntail"},
		"details in fence":  {original: fence + "html\n<details>\n</details>\n" + fence},
		"named in code":     {original: "- `<details>` on GitHub, closed by ``</details>``\n\ntext"},
		"lone close":        {original: fence + "\n</details>\n" + fence, quoted: true},
		"close before open": {original: "</details>\n<details>", quoted: true},
		"open fence":        {original: "see\n" + fence + "\ncode", quoted: true},
		"open comment":      {original: "a <!-- b", quoted: true},
		"crlf":              {original: "one\r\n\r\ntwo\r\n- [ ] three"},
		"quotes":            {original: "> said\n>\n> more\n\nreply"},
		"indented first":    {original: "    code\n\ntext"},
	} {
		for _, plain := range []bool{false, true} {
			body, err := callout.Compose(c.original, "New text.\n\nAfter: FT-2", plain)
			if err != nil {
				t.Errorf("%s: %v", name, err)

				continue
			}

			if got := strings.HasPrefix(body, "> "); got != (plain || c.quoted) {
				t.Errorf("%s (plain %v): quoted = %v\n%s", name, plain, got, body)
			}

			got, held, err := callout.Split(body + "\n")
			if err != nil || !held || got != (callout.Parts{Original: c.original, Rest: "New text.\n\nAfter: FT-2"}) {
				t.Errorf("%s: split = %+v, %v, %v", name, got, held, err)
			}

			again, err := callout.Compose(got.Original, "Newer.", plain)
			if err != nil || strings.Count(again, callout.Heading) != 1 {
				t.Errorf("%s: second compose = %v\n%s", name, err, again)
			}
		}
	}
}

func TestCollapsedOnlyWhenLong(t *testing.T) {
	t.Parallel()

	for original, open := range map[string]bool{
		"short":                      true,
		strings.Repeat("a\n", 30):    false,
		strings.Repeat("wide ", 200): false,
	} {
		body, err := callout.Compose(original, "new", false)
		if err != nil || strings.HasPrefix(body, "<details open>\n") != open {
			t.Errorf("open = %v, want %v (%v)", !open, open, err)
		}
	}
}

func TestComposeEdges(t *testing.T) {
	t.Parallel()

	if body, err := callout.Compose(" \n", "new", false); err != nil || body != "new" {
		t.Errorf("empty original = %q, %v; want the new text alone", body, err)
	}

	whole, _ := callout.Compose("old", "new", false)
	if _, err := callout.Compose("old", whole, false); err == nil {
		t.Error("a new text holding a callout was accepted")
	}
}

func TestSplitAHandEditedCallout(t *testing.T) {
	t.Parallel()

	body, _ := callout.Compose("old", "new", false)

	for name, broken := range map[string]string{
		"no close": strings.Replace(body, "</details>", "", 1),
		"no open":  strings.Replace(body, "<details open>\n", "", 1),
		// a note above it, whose fence hides the callout
		"open fence above": "Log:\n```\nboom\n\n" + body,
	} {
		if _, _, err := callout.Split(broken); !errors.Is(err, callout.ErrBroken) {
			t.Errorf("%s: err = %v, want ErrBroken", name, err)
		}

		// a broken edit must not hide a real line
		n := 0
		for range callout.Outside(broken) {
			n++
		}

		if want := strings.Count(broken, "\n") + 1; n != want {
			t.Errorf("%s: %d lines outside, want all %d", name, n, want)
		}
	}

	// text added above the callout still finds it
	want := callout.Parts{Original: "old", Rest: "Note.\n\nnew"}
	if got, held, err := callout.Split("Note.\n\n" + body); err != nil || !held || got != want {
		t.Errorf("note above = %+v, %v, %v", got, held, err)
	}

	// a task about the callout shows one as an example, and has none
	example := "Text.\n\n````\n" + body + "\n````\n"
	if got, held, err := callout.Split(example); err != nil || held || got.Rest != example {
		t.Errorf("example read as a callout: %v, %v", held, err)
	}
}
