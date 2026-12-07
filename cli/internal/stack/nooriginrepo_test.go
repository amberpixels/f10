package stack

import (
	"path/filepath"
	"testing"

	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
)

// A checkout with no origin still has a default branch: the local trunk.
// With an origin, the answer stays origin's HEAD.
func TestLocalDefaultWithNoOrigin(t *testing.T) {
	for _, tc := range []struct{ branch, configured, want string }{
		{"main", "", "main"},
		{"master", "", "master"},
		{"trunk", "trunk", "trunk"},
	} {
		t.Run(tc.branch, func(t *testing.T) {
			r := gitxtest.Init(t, filepath.Join(t.TempDir(), "repo"), tc.branch)
			if tc.configured != "" {
				r.Git("config", "init.defaultBranch", tc.configured)
			}

			r.Commit("2026-01-01T00:00:00Z", "a", "1", "first")
			r.Git("switch", "-q", "-c", "FT-1/thing")

			got, err := LocalDefault(t.Context(), r.Dir)
			if err != nil || got != tc.want {
				t.Errorf("LocalDefault = %q, %v, want %q", got, err, tc.want)
			}
		})
	}

	r := gitxtest.Clone(t, "repo")
	r.Commit("2026-01-01T00:00:00Z", "a", "1", "first")
	r.Git("push", "-q", "origin", "main")

	if _, err := LocalDefault(t.Context(), r.Dir); err == nil {
		t.Error("an origin with no HEAD read as a default branch, want the set-head error")
	}

	r.Git("remote", "set-head", "origin", "main")
	r.Git("switch", "-q", "-c", "other")

	if got, err := LocalDefault(t.Context(), r.Dir); err != nil || got != "main" {
		t.Errorf("with origin: LocalDefault = %q, %v, want main", got, err)
	}
}

// With no origin there is nothing to fetch, so a fetch is not a failure.
func TestFetchOnceWithNoOrigin(t *testing.T) {
	r := gitxtest.Init(t, filepath.Join(t.TempDir(), "repo"), "main")
	r.Commit("2026-01-01T00:00:00Z", "a", "1", "first")

	if err := (&FetchOnce{}).Fetch(t.Context(), r.Dir); err != nil {
		t.Errorf("fetch with no origin: %v", err)
	}
}
