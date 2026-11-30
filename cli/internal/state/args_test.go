package state

import (
	"testing"
	"time"
)

func TestArgsHandOver(t *testing.T) {
	dir, now := t.TempDir(), time.Unix(1_800_000_000, 0)

	if err := WriteArgs(dir, "s/1", "f10:ship", "FT-1 && /f10:finish", now); err != nil {
		t.Fatal(err)
	}

	if got, ok := ReadArgs(dir, "s/1", "ship", now.Add(time.Minute)); !ok || got != "FT-1 && /f10:finish" {
		t.Fatalf("read %q %v", got, ok)
	}

	if _, ok := ReadArgs(dir, "s/1", "plan", now); ok {
		t.Fatal("another skill's arguments were read")
	}

	if _, ok := ReadArgs(dir, "s/1", "ship", now.Add(time.Hour)); ok {
		t.Fatal("a stale hand-over was read")
	}
}
