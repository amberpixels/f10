package forge

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// A PullState is where a request stands and how large its change is.
type PullState struct {
	Title     string
	URL       string
	Status    string    // Open, Merged or Closed
	MergedAt  time.Time // zero unless merged
	ClosedAt  time.Time // zero unless closed
	Additions int
	Deletions int
}

// PullsState reads where each request stands, one GraphQL query per
// commitsChunk on GitHub and per gitlabChunk on GitLab. A query that fails
// is read again in two halves. A request that failed, or that the host does
// not know, is in the errors and not in the states.
func (h Host) PullsState(ctx context.Context, numbers []int) (map[int]PullState, map[int]error) {
	out, errs := map[int]PullState{}, map[int]error{}

	var mu sync.Mutex

	read, size := h.pullStates, commitsChunk
	if h.glab() {
		read, size = h.mergeRequestStates, gitlabChunk
	}

	eachChunk(numbers, size, func(chunk []int) {
		halved(chunk, func(part []int) error {
			found, err := read(ctx, part)
			if err != nil {
				return err
			}

			mu.Lock()
			defer mu.Unlock()

			for _, n := range part {
				if s, ok := found[n]; ok {
					out[n] = s
				} else {
					errs[n] = fmt.Errorf("request %d: %w", n, ErrNotFound)
				}
			}

			return nil
		}, func(n int, err error) {
			mu.Lock()
			defer mu.Unlock()

			errs[n] = err
		})
	})

	return out, errs
}

func (h Host) pullStates(ctx context.Context, numbers []int) (map[int]PullState, error) {
	const fields = "title url state mergedAt closedAt additions deletions"

	var payload struct {
		Data struct {
			Repository map[string]*struct {
				Title     string     `json:"title"`
				URL       string     `json:"url"`
				State     string     `json:"state"`
				MergedAt  *time.Time `json:"mergedAt"`
				ClosedAt  *time.Time `json:"closedAt"`
				Additions int        `json:"additions"`
				Deletions int        `json:"deletions"`
			} `json:"repository"`
		} `json:"data"`
	}

	if err := h.decode(ctx, &payload, pullsQuery(numbers, fields, "")...); err != nil {
		return nil, err
	}

	out := map[int]PullState{}

	for _, n := range numbers {
		p := payload.Data.Repository[pullAlias(n)]
		if p == nil {
			continue
		}

		out[n] = PullState{
			Title: p.Title, URL: p.URL, Status: Status(p.State),
			MergedAt: timeOf(p.MergedAt), ClosedAt: timeOf(p.ClosedAt),
			Additions: p.Additions, Deletions: p.Deletions,
		}
	}

	return out, nil
}

// mergeRequestStates is pullStates on GitLab.
func (h Host) mergeRequestStates(ctx context.Context, numbers []int) (map[int]PullState, error) {
	const fields = "iid title webUrl state mergedAt closedAt diffStatsSummary { additions deletions }"

	var nodes []struct {
		IID      string     `json:"iid"`
		Title    string     `json:"title"`
		WebURL   string     `json:"webUrl"`
		State    string     `json:"state"`
		MergedAt *time.Time `json:"mergedAt"`
		ClosedAt *time.Time `json:"closedAt"`
		Diff     *struct {
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"diffStatsSummary"`
	}

	if _, err := h.mergeRequestsQuery(ctx, numbers, fields, &nodes); err != nil {
		return nil, err
	}

	out := map[int]PullState{}

	for _, mr := range nodes {
		n, err := strconv.Atoi(mr.IID)
		if err != nil {
			return nil, fmt.Errorf("glab graphql: merge request iid %q", mr.IID)
		}

		s := PullState{
			Title: mr.Title, URL: mr.WebURL, Status: Status(mr.State),
			MergedAt: timeOf(mr.MergedAt), ClosedAt: timeOf(mr.ClosedAt),
		}
		if mr.Diff != nil {
			s.Additions, s.Deletions = mr.Diff.Additions, mr.Diff.Deletions
		}

		out[n] = s
	}

	return out, nil
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}

	return *t
}
