package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/amberpixels/f10/cli/internal/candidates"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/remote"
)

// A file somebody saved after it was read keeps their text.
func TestReplaceFileRefusesAMovedFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "x.md")

	if err := replaceFile(path, nil, true, []byte("a")); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		read    string
		missing bool
	}{{"other", false}, {"", true}} {
		if err := replaceFile(path, []byte(c.read), c.missing, []byte("b")); !errors.Is(err, errMoved) {
			t.Errorf("read %q, missing %t: %v", c.read, c.missing, err)
		}
	}

	if got, _ := os.ReadFile(path); string(got) != "a" {
		t.Errorf("got %q", got)
	}
}

// The schema cannot import the packages these defaults live in.
func TestDefaultsKeptElsewhere(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]int{"port": remote.DefaultPort, "local_port": remote.DefaultLocalPort} {
		if s, _ := facts.Describe(facts.UserRemoteFile, key); s.Default != strconv.Itoa(want) {
			t.Errorf("%s: the schema says %s, and the listener takes %d", key, s.Default, want)
		}
	}

	if s, _ := facts.Describe("", "candidates.limit"); s.Default != strconv.Itoa(candidates.DefaultLimit) {
		t.Errorf("candidates.limit: the schema says %s, and the pool lists %d", s.Default, candidates.DefaultLimit)
	}
}
