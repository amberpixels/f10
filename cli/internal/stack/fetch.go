package stack

import (
	"context"

	"github.com/amberpixels/f10/cli/internal/gitx"
)

// A FetchOnce fetches origin at most once, a tick's or a watcher pass's:
// every worktree shares the main checkout's remote refs, so one fetch serves
// them all. A failed fetch is not kept, so the next caller tries again. A
// nil one, a caller outside any tick, fetches every time.
type FetchOnce struct{ Done bool }

func (f *FetchOnce) Fetch(ctx context.Context, dir string) error {
	if f == nil {
		return fetchOrigin(ctx, dir)
	}

	if f.Done {
		return nil
	}

	if err := fetchOrigin(ctx, dir); err != nil {
		return err
	}

	f.Done = true

	return nil
}

// fetchOrigin fetches origin. A checkout with no origin has nothing to fetch.
func fetchOrigin(ctx context.Context, dir string) error {
	err := gitx.Fetch(ctx, dir)
	if err != nil {
		if has, herr := gitx.HasOrigin(ctx, dir); herr == nil && !has {
			return nil
		}
	}

	return err
}
