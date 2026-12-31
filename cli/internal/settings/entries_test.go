package settings_test

import (
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/target"
)

func (b *bench) entry(name string, person bool) settings.Entry {
	b.t.Helper()

	t, err := target.At(b.ctx, b.dir, false, "config")
	if err != nil {
		b.t.Fatal(err)
	}

	return settings.EntryOf(b.ctx, t, name, person)
}

// A setting says it changes nothing while the one it needs is not so, in the
// project and in the person's own file.
func TestASettingWaitsForAnother(t *testing.T) {
	b := newBench(t, "---\ndebug: off\nwatch: off\n---\n")

	for name, waits := range map[string]bool{
		"debug_costly": true, "watch_ci": true, "watch_catchup": true, "web_finish": true, "day_starts": true, "catchup": false,
	} {
		if e := b.entry(name, false); (e.Idle != "") != waits {
			t.Errorf("%s waits: %q, want %t", name, e.Idle, waits)
		}
	}

	b.put(b.project, "---\nwatch: report\nceiling: { finish: off }\nworkdays: [mon]\n---\n")

	for _, name := range []string{"debug_costly", "watch_ci", "watch_catchup", "web_finish", "day_starts"} {
		if e := b.entry(name, false); e.Idle != "" {
			t.Errorf("%s waits: %q, want it to count", name, e.Idle)
		}
	}

	if e := b.entry("remote.mcp", true); e.Idle == "" {
		t.Error("remote.mcp counts with the listener off")
	}

	b.put(filepath.Join(b.user, "remote", "config.json"), `{"enabled": true}`)

	if e := b.entry("remote.mcp", true); e.Idle != "" {
		t.Errorf("remote.mcp waits: %q", e.Idle)
	}
}

// What a reset brings back is the value of whoever is next: the edition, the
// person, what was found out, else the default.
func TestWhatAResetBringsBack(t *testing.T) {
	b := newBench(t, "---\nreports: pane\ncatchup: merge\nmerge_method: merge\n---\n")
	b.put(filepath.Join(b.user, "inbox.md"), "---\nreports: notify\n---\n")

	if f := b.entry("reports", false).Fallback; f == nil || f.Text != "notify" || !f.Origin.ByUser() {
		t.Errorf("reports falls back to %+v, want the person's notify", f)
	}

	if f := b.entry("reports", true).Fallback; f == nil || f.Text != "status" || f.Origin.Declared() {
		t.Errorf("the person's reports falls back to %+v, want the default", f)
	}

	if f := b.entry("catchup", false).Fallback; f == nil || f.Text != "rebase" {
		t.Errorf("catchup falls back to %+v, want the default", f)
	}

	if f := b.entry("merge_method", false).Fallback; f == nil || f.Text == "" && f.Note == "" {
		t.Errorf("merge_method falls back to %+v, want it said in words", f)
	}

	for _, name := range []string{"debug", "workdays"} {
		if f := b.entry(name, false).Fallback; f != nil {
			t.Errorf("%s, which nobody set, falls back to %+v", name, f)
		}
	}
}

// A default that is said in words is a note and never a value, or a page
// would save the words.
func TestADefaultInWordsIsNoValue(t *testing.T) {
	b := newBench(t, "---\ncandidates: { limit: 20 }\n---\n")

	for _, name := range []string{"candidates.backlog", "candidates.deeper"} {
		if e := b.entry(name, false); e.Text != "" || e.Note == "" {
			t.Errorf("%s = %q, note %q, want the note alone", name, e.Text, e.Note)
		}
	}
}

func TestAResetBringsTheEditionsValueBack(t *testing.T) {
	b := newBench(t, "---\nedition: acme\nmerge_method: squash\n---\n")
	b.acme()

	f := b.entry("merge_method", false).Fallback
	if f == nil || f.Text != "squash" || f.Origin.Layer != edition.BakedLayer {
		t.Errorf("merge_method falls back to %+v, want the edition's squash", f)
	}
}
