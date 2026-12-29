package prpart_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/prpart"
	"github.com/amberpixels/f10/cli/internal/trace"
)

func block(t *testing.T) string {
	t.Helper()

	b, err := trace.RenderState(trace.State{Task: "FT-12", Step: "pr"})
	if err != nil {
		t.Fatal(err)
	}

	return b
}

// On a host that closes by keyword the declaration also turns the keyword,
// and undoing it turns both back.
func TestBodyOnAKeywordHost(t *testing.T) {
	t.Parallel()

	p := forge.PR{Title: "FT-12: half", Body: "First half.\n\nCloses #12\n\n" + block(t) + "\n"}

	body, err := prpart.Body(p, "12", true, "the CLI half")
	if err != nil {
		t.Fatal(err)
	}

	if forge.Closes(body, "12") || !strings.Contains(body, "Part of #12") {
		t.Errorf("the keyword still closes:\n%s", body)
	}

	p.Body = body
	if part, left := prpart.Declared(p); !part || left != "the CLI half" {
		t.Errorf("declared = %v, %q", part, left)
	}

	back, err := prpart.Body(p, "12", false, "")
	if err != nil {
		t.Fatal(err)
	}

	p.Body = back
	if part, _ := prpart.Declared(p); part || !forge.Closes(back, "12") {
		t.Errorf("undone body still declares, or no longer closes:\n%s", back)
	}
}

// A tracker with no closing keyword keeps the declaration in the block alone.
func TestBodyWithNoKeyword(t *testing.T) {
	t.Parallel()

	p := forge.PR{Title: "ABC-12: half", Body: "First half.\n\n" + block(t) + "\n"}

	body, err := prpart.Body(p, "", true, "")
	if err != nil {
		t.Fatal(err)
	}

	p.Body = body
	if part, left := prpart.Declared(p); !part || left != "" {
		t.Errorf("declared = %v, %q", part, left)
	}
}

// With no block and no keyword there is nowhere to keep it.
func TestBodyWithNoPlace(t *testing.T) {
	t.Parallel()

	if _, err := prpart.Body(forge.PR{Body: "Just text."}, "", true, ""); !errors.Is(err, prpart.ErrNoPlace) {
		t.Errorf("err = %v, want ErrNoPlace", err)
	}

	// traces off on a keyword host: the keyword alone carries it
	body, err := prpart.Body(forge.PR{Body: "Text.\n\nCloses #12\n"}, "12", true, "")
	if err != nil || forge.Closes(body, "12") {
		t.Errorf("body %q, err %v", body, err)
	}
}

// A description drafted again for a declared part closes nothing, and one
// for a request that declared none is left as drafted.
func TestRedraftKeepsADeclaredPartOpen(t *testing.T) {
	t.Parallel()

	fresh := "All of it, again.\n\nCloses #12\n"

	declared, err := trace.RenderState(trace.State{Task: "FT-12", Step: "pr", Part: true})
	if err != nil {
		t.Fatal(err)
	}

	if got := prpart.Redraft(forge.PR{Body: "Old.\n\n" + declared}, fresh, "12"); forge.Closes(got, "12") ||
		!strings.Contains(got, "Part of #12") {
		t.Errorf("a declared part's new draft still closes:\n%s", got)
	}

	// traces off: no block, and the held body's `Part of` is the declaration
	if got := prpart.Redraft(forge.PR{Body: "Old.\n\nPart of #12\n"}, fresh, "12"); forge.Closes(got, "12") {
		t.Errorf("a part declared by its body alone closes again:\n%s", got)
	}

	if got := prpart.Redraft(forge.PR{Body: "Old.\n\nPart of #7\nCloses #12\n"}, fresh, "12"); got != fresh {
		t.Errorf("another task's Part of line turned this one's keyword:\n%s", got)
	}

	if got := prpart.Redraft(forge.PR{Body: "Old.\n\n" + block(t)}, fresh, "12"); got != fresh {
		t.Errorf("an undeclared request's draft changed:\n%s", got)
	}
}
