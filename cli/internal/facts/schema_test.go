package facts

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/yamledit"
)

func TestSchemaIsWhole(t *testing.T) {
	t.Parallel()

	names := map[string]bool{}

	for _, s := range Settings {
		name := s.Name()
		if s.Key == KeyWorkdays && !s.Project {
			name += " --global"
		}

		if names[name] {
			t.Errorf("%s: two settings have the name", name)
		}

		names[name] = true

		if s.Label == "" || s.What == "" || s.Kind == nil || s.Kind.Shape().Name == "" {
			t.Errorf("%s: no label, text or kind", name)

			continue
		}

		if s.Default == "" && s.DefaultNote == "" {
			t.Errorf("%s: says nothing of its default", name)
		}

		if s.Default != "" {
			if _, err := s.Kind.Parse(s.Default); err != nil {
				t.Errorf("%s: the default does not pass its own kind: %v", name, err)
			}
		}

		if !s.Project && s.User == "" {
			t.Errorf("%s: no file may hold it", name)
		}

		checkWords(t, name, s)

		if (s.Group == "") == s.Project || (s.UserGroup == "") == (s.User != "") {
			t.Errorf("%s: a section for each place it can be in, and for no other: %q, %q", name, s.Group, s.UserGroup)
		}

		for value := range s.Asks {
			if _, err := s.Kind.Parse(value); err != nil {
				t.Errorf("%s: asks about a value it does not take: %v", name, err)
			}
		}
	}

	for file, typ := range map[string]reflect.Type{
		UserAgentsFile: reflect.TypeFor[userAgents](), UserPacesFile: reflect.TypeFor[userPaces](),
	} {
		for f := range typ.Fields() {
			key := f.Tag.Get("yaml")
			if key == "ceiling" {
				continue // it is there to be refused
			}

			if s, ok := Describe(file, key); !ok || s.User != file {
				t.Errorf("%s: %s has no entry that names the file", file, key)
			}
		}
	}
}

// checkWords is what a page needs of a choice and of a dependence.
func checkWords(t *testing.T, name string, s Setting) {
	t.Helper()

	if shape := s.Kind.Shape(); s.ByHand == "" && (shape.Name == shapeChoice || shape.Name == shapeChoices) {
		for _, value := range shape.Choices {
			if s.Words[value].Label == "" {
				t.Errorf("%s: no words for %s", name, value)
			}
		}

		if len(s.Words) != len(shape.Choices) {
			t.Errorf("%s: words for %d values, and it takes %d", name, len(s.Words), len(shape.Choices))
		}
	}

	if s.Needs == nil {
		return
	}

	p, err := Find(s.Needs.Name, !s.Project)
	if err != nil || !p.Shared {
		t.Errorf("%s: needs %s, which is no shared setting: %v", name, s.Needs.Name, err)

		return
	}

	value := s.Needs.Is + s.Needs.Not
	if _, err := p.Kind.Parse(value); err != nil || s.Needs.Words == "" || (s.Needs.Is == "") == (s.Needs.Not == "") {
		t.Errorf("%s: needs %s to be %q: %v", name, s.Needs.Name, value, err)
	}
}

// Every fact f10 config prints is a setting a command can name, and what
// `get` gives of it is what `set` takes.
func TestEveryFactHasAPlace(t *testing.T) {
	t.Parallel()

	for _, main := range []string{"# demo\n", fm(everyKey)} {
		eff := buildWith(t, main, "")
		for _, f := range eff.Facts {
			p, err := Find(f.Key, false)
			if err != nil {
				t.Errorf("%s: %v", f.Key, err)

				continue
			}

			text, _ := eff.InForce(p)
			if text == "" {
				if n, _ := eff.Written(p); n != nil {
					t.Errorf("%s is written and reads as nothing", f.Key)
				}

				continue
			}

			value, err := p.Kind.Parse(text)
			if err != nil {
				t.Errorf("%s: %q cannot be given back: %v", f.Key, text, err)

				continue
			}

			if n, _ := eff.Written(p); n != nil && !yamledit.Equal(Like(p.Kind, value, n), n) {
				t.Errorf("%s: %q reads back as another value", f.Key, text)
			}
		}
	}
}

func TestKinds(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, text, back, bad string }{
		{"watch_ci", "on", "on", ""},
		{"watch_ci", " on ", "on", ""},
		{"watch_ci", "yes", "", "not one of on, off"},
		{"watch_ci", "", "", "the value is empty"},
		{"stale_after", "off", "off", ""},
		{"stale_after", "2w", "2w", ""},
		{"stale_after", "soon", "", "number of days or weeks"},
		{"day_starts", "13:00", "", "after 12:00"},
		{"bundle_max_lines", "0", "", "positive number"},
		{"candidates.limit", "-1", "", "positive number"},
		{"candidates.backlog", "[]", "[]", ""},
		{"candidates.backlog", "Todo, Doing", "Todo, Doing", ""},
		{"candidates.backlog", `[Todo, "a, b"]`, `[Todo, "a, b"]`, ""},
		{"candidates.backlog", "[a", "", "not a list"},
		{"workdays", "mon, Tue", "mon, Tue", ""},
		{"workdays", "on", "on", ""},
		{"workdays", "someday", "", "is not a day"},
		{"batch_env", "A, B C", "", "not an environment variable name"},
		{"flows.default", "plan → implement -> pr", "plan implement pr", ""},
		{"flows.default", "[plan, implement, pr]", "plan implement pr", ""},
		{"flows.default", "implement finish", "", "finish merges an open PR"},
		{"flows.next", "", "", "reserved"},
		{"agents.review", "opus:high", "opus:high", ""},
		{"agents.review", "claude:opus:warp", "", "not an effort"},
		{"agents.plan.bug", "opus", "opus", ""},
		{"agents.plan.x", "", "", "not a task kind"},
		{"agents", "{review: opus, plan: haiku}", "{review: opus, plan: haiku}", ""},
		{"agents", "{plan.x: opus}", "", "not a task kind"},
		{"paces.fast.review", "{by: local, rounds: 2}", "{by: local, rounds: 2}", ""},
		{"paces.fast.review", "local", "local", ""},
		{"paces.fast.review", "{rounds: 9}", "", "not 1 or 2"},
		{"paces.fast.review", "{speed: 9}", "", "not a dial"},
		{"paces.fast.implement", "off", "", "cannot be off"},
		{"paces.fast", "{judge: off}", "{judge: off}", ""},
		{"ceiling.finish", "off", "off", ""},
		{"ceiling.judge", "off", "", "never skips"},
		{"ceiling.except", "ultra", "ultra", ""},
		{"services.web", "{command: bin/dev, port: task}", "{command: bin/dev, port: task}", ""},
		{"services.web", "{port: task}", "", "command: is missing"},
		{"services.web", "{command: x, prot: 1}", "", "prot is not a key it takes"},
		{"verify", "[{run: just test, paths: [cli/**]}]", "[{run: just test, paths: [cli/**]}]", ""},
		{"verify", "[]", "", "the list is empty"},
		{"verify", "foo", "", `"foo" does not fit there; write it like [{run:`},
		{"services.web", "bin/dev", "", `"bin/dev" does not fit there; write it like {command:`},
		{"flows.default", "[{a: b}]", "", "part of it does not fit there; write it like plan implement"},
		{"paces.fast.review", "[a]", "", "a map of dials or one word like off"},
		{"tracker.id", "nope", "", "no id format"},
		{"tracker.title", "bare", "", "needs {title}"},
		{"tracker.create.assignee", "@me", "", "write `me`"},
		{"tracker.status", "off", "off", ""},
		{"tracker.status.started", "In progress", "In progress", ""},
		{"tracker.status.going", "", "", "is not one of started"},
		{"tracker.priority.high", "p1, urgent", "p1, urgent", ""},
		{"review.trigger", "automatic", "automatic", ""},
		{"web.pages.now.blocks", "cards, timeline", "cards, timeline", ""},
		{"web.theme.colors.accent", "#fff", "#fff", ""},
		{"notify", "say hi\nsay ho", "say hi\nsay ho", ""},
		{"visibility", "public\nx", "", "more than one line"},
	} {
		var (
			value *yaml.Node
			back  string
		)

		p, err := Find(c.name, false)
		if err == nil {
			if value, err = p.Kind.Parse(c.text); err == nil {
				back = p.Kind.Format(value)
			}
		}

		if (err == nil) != (c.bad == "") || err != nil && !strings.Contains(err.Error(), c.bad) || back != c.back {
			t.Errorf("%s %q = %q, %v; want %q %q", c.name, c.text, back, err, c.back, c.bad)
		}
	}
}

func TestFind(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name string
		user bool
		file string
		path []string
		bad  string
	}{
		{"watch", false, "", []string{"watch"}, ""},
		{"watch", true, "", nil, "leave out --global"},
		{"agents.review", false, "", []string{"agents", "review"}, ""},
		{"agents.review", true, UserAgentsFile, []string{"agents", "review"}, ""},
		{"agents.plan.bug", true, UserAgentsFile, []string{"agents", "plan.bug"}, ""},
		{"paces.fast.review", true, UserPacesFile, []string{"paces", "fast", "review"}, ""},
		{"workdays", false, "", []string{"workdays"}, ""},
		{"workdays", true, UserStandupFile, []string{"workdays"}, ""},
		{"notify", false, UserInboxFile, []string{"notify"}, ""},
		{"notify", true, UserInboxFile, []string{"notify"}, ""},
		{"board.groups.my work", false, UserBoardFile, []string{"groups", "my work"}, ""},
		{"standup.groups.work", true, UserStandupFile, []string{"groups", "work"}, ""},
		{"standup.upkeep", false, "", []string{"standup", "upkeep"}, ""},
		{"atlas.projects.a.b", false, UserAtlasFile, []string{"projects", "a.b"}, ""},
		{"remote.port", false, UserRemoteFile, []string{"port"}, ""},
		{"port", false, "", nil, "near it: remote.port"},
		{"groups.work", false, "", nil, "near it: board.groups, standup.groups"},
		{"mergemethod", false, "", nil, "near it: merge_method"},
		{"watch.x", false, "", nil, "no setting is named"},
		{"tracker.title.x", false, "", nil, "no setting is named"},
		{"qqqqqqqq", false, "", nil, "config` lists them"},
		{"drive_env", false, "", nil, "rename it to `batch_env`"},
	} {
		p, err := Find(c.name, c.user)
		if (err == nil) != (c.bad == "") || err != nil && !strings.Contains(err.Error(), c.bad) {
			t.Errorf("%s user=%t: %v, want %q", c.name, c.user, err, c.bad)
		} else if err == nil && (p.File != c.file || !slices.Equal(p.Path, c.path)) {
			t.Errorf("%s user=%t: %q %q", c.name, c.user, p.File, p.Path)
		}
	}
}

func TestStaleAfterOff(t *testing.T) {
	t.Parallel()

	if eff := buildWith(t, fm("stale_after: off\n"), ""); eff.StaleAfter.On() || eff.Errors() != "" {
		t.Errorf("off = %+v, %s", eff.StaleAfter, eff.Errors())
	}
}

// A worktree's tracker replaces main's whole, so main's title is not what
// applies there.
func TestWrittenFollowsTheLayers(t *testing.T) {
	t.Parallel()

	eff := buildWith(t, fm("tracker: {kind: github, title: \"{n} {title}\"}\nagents: {plan: opus, review: opus}\n"),
		fm("tracker: {kind: github}\nagents: {review: haiku}\n"))

	for name, want := range map[string]string{
		"tracker.title": "{id}: {title}", "agents.plan": "opus", "agents.review": "haiku", "tracker.id": "DEM-###",
	} {
		p, err := Find(name, false)
		if err != nil {
			t.Fatal(err)
		}

		if got, _ := eff.InForce(p); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
