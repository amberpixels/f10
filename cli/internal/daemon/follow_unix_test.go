//go:build unix

package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

// A follow lease marks its log while held, and its release leaves no file;
// a file a killed follower left behind reads unfollowed.
func TestFollowLease(t *testing.T) {
	log := filepath.Join(t.TempDir(), "run.log")

	release, err := FollowLease(log)
	if err != nil {
		t.Fatal(err)
	}

	if !Followed(log) {
		t.Error("a held lease reads unfollowed")
	}

	release()

	if Followed(log) {
		t.Error("a released lease reads followed")
	}

	if left, _ := filepath.Glob(log + followSuffix + "*"); len(left) != 0 {
		t.Errorf("release left %v", left)
	}

	if err := os.WriteFile(log+followSuffix+"999999", []byte("pid=999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if Followed(log) {
		t.Error("an unlocked leftover lock file reads followed")
	}
}

func TestReportRoundTrip(t *testing.T) {
	log := filepath.Join(t.TempDir(), "run.log")

	if _, ok := ReadReport(log); ok {
		t.Fatal("a report with no sidecar")
	}

	want := Report{Offset: 42, Text: "\nGH-1:  done\noffset 7\n"}
	if err := WriteReport(ReportPath(log), want); err != nil {
		t.Fatal(err)
	}

	if got, ok := ReadReport(log); !ok || got != want {
		t.Errorf("read %+v, want %+v", got, want)
	}

	if err := WriteReport(ReportPath(log), Report{Offset: -1, Text: "x\n"}); err != nil {
		t.Fatal(err)
	}

	if got, _ := ReadReport(log); got != (Report{Offset: -1, Text: "x\n"}) {
		t.Errorf("no offset: read %+v", got)
	}
}
