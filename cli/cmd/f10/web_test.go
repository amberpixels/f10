package main

import (
	"strings"
	"testing"
)

// f10 web and f10 now have no alias: each command's old name fails as any
// unknown one does.
func TestTheOldCommandsAreUnknown(t *testing.T) {
	for _, name := range []string{"dashboard", "day"} {
		_, old := runApp(t, name, "--json").outErr()
		_, unknown := runApp(t, "nosuch", "--json").outErr()

		if old == nil || unknown == nil {
			t.Fatalf("%s: %v, nosuch: %v, want both refused", name, old, unknown)
		}

		if got, want := old.Error(), strings.ReplaceAll(unknown.Error(), "nosuch", name); got != want {
			t.Errorf("%s is refused with %q, an unknown command with %q", name, got, want)
		}
	}
}

// A project that still has an old setting hears which one to rename, before
// anything opens.
func TestWebRefusesARetiredSetting(t *testing.T) {
	t.Chdir(paceRepo(t, "dashboard_finish: on\n", ""))

	_, err := runApp(t, "web", "--link").outErr()
	if err == nil || !strings.Contains(err.Error(), "rename it to `web_finish`") {
		t.Errorf("err = %v, want the setting's new name", err)
	}
}

// The page's flag has no alias either.
func TestWebHasNoFlagForToday(t *testing.T) {
	for _, flag := range []string{"--today", "--day"} {
		if _, err := runApp(
			t,
			"web",
			"--link",
			flag,
		).outErr(); err == nil ||
			!strings.Contains(err.Error(), "not defined") {
			t.Errorf("%s: err = %v, want an unknown flag", flag, err)
		}
	}
}
