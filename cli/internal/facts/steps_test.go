package facts

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
)

// A step nobody described would show on a page by its bare name, and an
// option the check refuses could never be saved.
func TestEveryStepHasWords(t *testing.T) {
	t.Parallel()

	for _, name := range append(flow.StepsOf(flow.EntryStep), "plan") {
		if s := stepNamed(name); s.Own || s.Label == "" || s.About == "" {
			t.Errorf("%s has no words: %+v", name, s)
		}
	}

	for _, s := range steps {
		if (s.ArgLabel == "") != (len(s.Args) == 0 && s.Example == "") {
			t.Errorf("%s: its argument is half described", s.Name)
		}

		for _, a := range append(slices.Clone(s.Args), Arg{Value: s.Example}) {
			entry := flow.Entry{Step: s.Name, Arg: a.Value}.Written()

			written := []string{"plan", "implement", "pr", entry}
			if s.Stands == StandsFirst {
				written = []string{entry, "implement"}
			}

			if bad := checkFlow("default", written, false); len(bad) > 0 {
				t.Errorf("%s: %v", entry, bad)
			}
		}
	}

	for key := range SpawnerReach {
		if reachWords[key].About == "" {
			t.Errorf("%s has a model of its own and no words", key)
		}
	}
}

func TestMistakesSayWhere(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, value string
		want        []Mistake
	}{
		{"flows.x", "implement pr finish demo", []Mistake{{Step: 2, Text: "finish comes last"}}},
		{"flows.x", "judge implement plan", []Mistake{{Step: 0, Text: "lead with plan"}, {Step: 2, Text: "plan comes first"}}},
		{"flows.x", "implement pr[pr]", []Mistake{{Step: 1, Field: "label", Text: "is a step's name"}}},
		{"flows.x", `[{"step":"deploy","arg":"my env"}]`, []Mistake{{Step: 0, Text: "no space in it"}}},
		{"services.x", `{"command":"a","port":"task","scope":"shared"}`, []Mistake{{Step: -1, Field: "port", Text: "a shared service has none"}}},
		{"services.x", `{"command":"a","port_base":"1"}`, []Mistake{{Step: -1, Field: "port_base", Text: "only a `port: task`"}}},
		{"services.x", `{"port":"3"}`, []Mistake{{Step: -1, Field: "command", Text: "is missing"}}},
		{"agents", `{"review":{"effort":"warp"},"plan.x":"opus","judge":"opus"}`, []Mistake{
			{Setting: "review", Step: -1, Field: "effort", Text: "not an effort"}, {Setting: "plan.x", Step: -1, Text: "not a task kind"},
		}},
	} {
		p, err := Find(c.name, false)
		if err != nil {
			t.Fatal(err)
		}

		_, err = p.Kind.Parse(c.value)

		var got MistakesError
		if err != nil && !errors.As(err, &got) {
			got = In("", err)
		}

		if !slices.EqualFunc(got, c.want, func(g, w Mistake) bool {
			return g.Setting == w.Setting && g.Step == w.Step && g.Field == w.Field && strings.Contains(g.Text, w.Text)
		}) {
			t.Errorf("%s %s: %+v, want %+v", c.name, c.value, got, c.want)
		}
	}

	_, err := Find("flows.Bad", false)
	if got, ok := errors.AsType[MistakesError](err); !ok || got[0].Field != "name" {
		t.Errorf("a wrong name: %v", err)
	}
}

// A label is refused for a step of another flow, so the one that is wrong
// need not be the one that was changed.
func TestAMistakeCanBeOfAnotherFlow(t *testing.T) {
	t.Parallel()

	block := "flows:\n  a: implement e2e\n  b: implement pr[e2e]\nservices:\n" +
		"  web: {command: x, port: 3000}\n  api: {command: y, port: 3000}\n"

	var got []string
	for _, w := range WrongIn([]byte(block)) {
		got = append(got, w.Setting+" "+w.Field)
	}

	slices.Sort(got)

	if want := []string{"flows.b label", "services.api port", "services.web port"}; !slices.Equal(got, want) {
		t.Errorf("wrong are %q, want %q", got, want)
	}
}

// What a page is given in parts can be given back and says the same.
func TestPartsThereAndBack(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, value, parts string }{
		{
			"flows.x", "plan implement cleanup:code,prose pr[polish]",
			`[{"step":"plan"},{"step":"implement"},{"step":"cleanup","arg":"code,prose"},{"step":"pr","label":"polish"}]`,
		},
		{"agents.review", "opus:high", `{"model":"opus","effort":"high"}`},
		{"agents.review", "low", `{"effort":"low"}`},
		{"agents.review", "claude:opus:high", `{"kind":"claude","model":"opus","effort":"high"}`},
		{
			"services.x", "{command: \"a: b\", port: task, port_base: 4000, env: {V: 1.10, W: on}}",
			`{"command":"a: b","env":{"V":"1.10","W":"on"},"port":"task","port_base":"4000"}`,
		},
	} {
		p, err := Find(c.name, false)
		if err != nil {
			t.Fatal(err)
		}

		parts := PartsOf(p.Kind, c.value)
		if parts != c.parts {
			t.Errorf("%s in parts is %s, want %s", c.value, parts, c.parts)
		}

		if !json.Valid([]byte(parts)) {
			t.Errorf("%s is no JSON", parts)
		}

		back, err := p.Kind.Parse(parts)
		if err != nil {
			t.Errorf("%s: %v", parts, err)

			continue
		}

		if again := PartsOf(p.Kind, p.Kind.Format(back)); again != c.parts {
			t.Errorf("%s came back as %s", c.parts, again)
		}
	}
}

func TestStepsForAProject(t *testing.T) {
	t.Parallel()

	eff := buildWith(t, "---\nflows: {default: plan implement e2e-run pr}\n---\n", "")
	list := eff.StepsFor(nil, edition.Edition{})

	last := list[len(list)-1]
	if last.Name != "e2e-run" || last.Label != "E2e run" || !last.Own || len(list) != len(steps)+1 {
		t.Errorf("the steps end in %+v", last)
	}
}
