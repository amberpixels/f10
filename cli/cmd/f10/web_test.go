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
