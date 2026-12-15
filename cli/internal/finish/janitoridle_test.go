package finish

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// An idle idea is archived; a plan, a linked branch or a recent touch each
// keeps one on its own.
func TestJanitorExpiresIdleIdeas(t *testing.T) {
	repo := testkit.InitRepo(t, t.TempDir(), "main")
	repo.Commit("2026-12-01T10:00:00Z", "a", "a\n", "init")

	root := storage.Root(t.TempDir())
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	old := now.Add(-IdleIdea - time.Hour)

	if err := os.MkdirAll(transient.Dir(root), 0o750); err != nil {
		t.Fatal(err)
	}

	for n, touched := range map[string]time.Time{"1": old, "2": old, "3": old, "4": now.Add(-time.Hour)} {
		path := transient.Dir(root) + "/000" + n + "-idea.md"
		if err := os.WriteFile(path, []byte("# Idea\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(path, touched, touched); err != nil {
			t.Fatal(err)
		}
	}

	// FT-T2 has a plan, FT-T3 a branch, FT-T4 was touched an hour ago
	if err := os.MkdirAll(root.Plans(), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(root.Plan("FT-T2"), []byte("# plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo.Git("branch", "an-idea")

	if err := branchmeta.Set(t.Context(), repo.Dir, "an-idea", branchmeta.Task, "FT-T3"); err != nil {
		t.Fatal(err)
	}

	var expired []string

	j := &Sweeper{In: JanitorInput{
		Main: repo.Dir, Prefix: "FT", Storage: root, Now: func() time.Time { return now },
		Expire: func(_ context.Context, r ref.Ref) error {
			expired = append(expired, r.ID)

			return nil
		},
	}}

	j.expireIdeas(t.Context())

	if !slices.Equal(expired, []string{"FT-T1"}) {
		t.Errorf("expired %v, want only FT-T1", expired)
	}
}
