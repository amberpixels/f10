package facts

import (
	"slices"
	"strings"
	"testing"
)

func TestTrackerKinds(t *testing.T) {
	t.Parallel()

	eff := buildWith(t, "---\ntracker:\n  kinds: {bug: [type:bug], spike: []}\n"+
		"  create: {status: Todo, labels: triage}\n---\n", "")
	if eff.Errors() != "" {
		t.Fatalf("errors: %q", eff.Errors())
	}

	for kind, want := range map[string][]string{
		"bug": {"type:bug"}, "refactor": {"refactor"}, "spike": {}, "feature": nil,
	} {
		got, _, err := eff.KindLabels(kind)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("KindLabels(%s) = %v, %v; want %v", kind, got, err, want)
		}
	}

	if _, _, err := eff.KindLabels("chore"); err == nil {
		t.Error("an unknown kind was taken")
	}

	if eff.CreateStatus != "Todo" || !slices.Equal(eff.CreateLabels, []string{"triage"}) {
		t.Errorf("create: %q %v", eff.CreateStatus, eff.CreateLabels)
	}

	// a configured label reads back as its kind, before the built-in ones
	for labels, want := range map[string]string{
		"Type:Bug": "bug", "defect": "bug", "tech-debt": "refactor", "ui,question": "",
	} {
		if got := eff.KindOf("", strings.Split(labels, ",")); got != want {
			t.Errorf("KindOf(%s) = %q, want %q", labels, got, want)
		}
	}

	// an issue type that names a kind wins over the built-in labels and
	// loses to a label tracker.kinds declares, and any other type falls through
	for _, tc := range []struct{ issueType, label, want string }{
		{"Bug", "tech-debt", "bug"},
		{"Feature", "type:bug", "bug"},
		{"feature", "defect", "feature"},
		{"Task", "defect", "bug"},
		{"Task", "ui", ""},
	} {
		if got := eff.KindOf(tc.issueType, []string{tc.label}); got != tc.want {
			t.Errorf("KindOf(%s, %s) = %q, want %q", tc.issueType, tc.label, got, tc.want)
		}
	}
}

func TestTrackerKindsRefused(t *testing.T) {
	t.Parallel()

	bad := buildWith(t, "---\ntracker:\n  kinds: {chore: [c], bug: [x], refactor: [X]}\n---\n", "")
	for _, want := range []string{`"chore" is not one of`, `label "X" is listed under both bug and refactor`} {
		if !strings.Contains(bad.Errors(), want) {
			t.Errorf("errors miss %q: %q", want, bad.Errors())
		}
	}
}
