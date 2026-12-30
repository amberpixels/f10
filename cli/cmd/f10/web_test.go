package main

import (
	"strings"
	"testing"
)

// f10 web has no alias: the command's old name fails as any unknown one does.
func TestTheOldWebCommandIsUnknown(t *testing.T) {
	_, old := runApp(t, "dashboard", "--link").outErr()
	_, unknown := runApp(t, "nosuch", "--link").outErr()

	if old == nil || unknown == nil {
		t.Fatalf("dashboard: %v, nosuch: %v, want both refused", old, unknown)
	}

	if got, want := old.Error(), strings.ReplaceAll(unknown.Error(), "nosuch", "dashboard"); got != want {
		t.Errorf("dashboard is refused with %q, an unknown command with %q", got, want)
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
