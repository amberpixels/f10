package forge

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A PullState is where a request stands and how large its change is.
type PullState struct {
	Title     string
	URL       string
	Status    string // Open, Merged or Closed
	Draft     bool
	HeadSHA   string
	MergedAt  time.Time // zero unless merged
	ClosedAt  time.Time // zero unless closed
	UpdatedAt time.Time
	Additions int
	Deletions int
	Checks    string // Green, Red, Pending or "" with none: the head's rollup
	// Mergeable is "" while the host has not worked it out
	Mergeable string
	Decision  string // Approved, ChangesRequested, ReviewRequired or ""
	// Review is the latest review, zero with none. GitLab's batch gives none
	Review Review
}

// pullStateFields is what PullsState asks of each request on GitHub.
const pullStateFields = "title url state isDraft headRefOid mergedAt closedAt updatedAt additions deletions " +
	"reviewDecision mergeable mergeStateStatus " +
	"commits(last: 1) { nodes { commit { statusCheckRollup { state } } } } " +
	"reviews(last: 1) { nodes { author { login } state submittedAt } }"

// mergeRequestStateFields is pullStateFields on GitLab.
const mergeRequestStateFields = "iid title webUrl state draft diffHeadSha mergedAt closedAt updatedAt approved " +
	"detailedMergeStatus headPipeline { status } diffStatsSummary { additions deletions }"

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
	var payload struct {
		Data struct {
			Repository map[string]*struct {
				Title      string     `json:"title"`
				URL        string     `json:"url"`
				State      string     `json:"state"`
				IsDraft    bool       `json:"isDraft"`
				HeadOID    string     `json:"headRefOid"`
				MergedAt   *time.Time `json:"mergedAt"`
				ClosedAt   *time.Time `json:"closedAt"`
				UpdatedAt  *time.Time `json:"updatedAt"`
				Additions  int        `json:"additions"`
				Deletions  int        `json:"deletions"`
				Decision   string     `json:"reviewDecision"`
				Mergeable  string     `json:"mergeable"`
				MergeState string     `json:"mergeStateStatus"`
				Commits    struct {
					Nodes []struct {
						Commit struct {
							Rollup *struct {
								State string `json:"state"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
				Reviews struct {
					Nodes []struct {
						Author struct {
							Login string `json:"login"`
						} `json:"author"`
						State       string    `json:"state"`
						SubmittedAt time.Time `json:"submittedAt"`
					} `json:"nodes"`
				} `json:"reviews"`
			} `json:"repository"`
		} `json:"data"`
	}

	if err := h.decode(ctx, &payload, pullsQuery(numbers, pullStateFields, "")...); err != nil {
		return nil, err
	}

	out := map[int]PullState{}

	for _, n := range numbers {
		p := payload.Data.Repository[pullAlias(n)]
		if p == nil {
			continue
		}

		st := PullState{
			Title: p.Title, URL: p.URL, Status: Status(p.State), Draft: p.IsDraft, HeadSHA: p.HeadOID,
			MergedAt: timeOf(p.MergedAt), ClosedAt: timeOf(p.ClosedAt), UpdatedAt: timeOf(p.UpdatedAt),
			Additions: p.Additions, Deletions: p.Deletions,
			Decision: decision(p.Decision), Mergeable: mergeable(p.Mergeable, p.MergeState, ""),
		}

		if c := p.Commits.Nodes; len(c) > 0 && c[0].Commit.Rollup != nil {
			st.Checks = rollupState(c[0].Commit.Rollup.State)
		}

		if r := p.Reviews.Nodes; len(r) > 0 {
			st.Review = Review{Author: r[0].Author.Login, State: reviewState(r[0].State), At: r[0].SubmittedAt}
		}

		out[n] = st
	}

	return out, nil
}

// mergeRequestStates is pullStates on GitLab.
func (h Host) mergeRequestStates(ctx context.Context, numbers []int) (map[int]PullState, error) {
	var nodes []struct {
		IID       string     `json:"iid"`
		Title     string     `json:"title"`
		WebURL    string     `json:"webUrl"`
		State     string     `json:"state"`
		Draft     bool       `json:"draft"`
		HeadSHA   string     `json:"diffHeadSha"`
		MergedAt  *time.Time `json:"mergedAt"`
		ClosedAt  *time.Time `json:"closedAt"`
		UpdatedAt *time.Time `json:"updatedAt"`
		Approved  bool       `json:"approved"`
		Merge     string     `json:"detailedMergeStatus"`
		Pipeline  *struct {
			Status string `json:"status"`
		} `json:"headPipeline"`
		Diff *struct {
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"diffStatsSummary"`
	}

	if _, err := h.mergeRequestsQuery(ctx, numbers, mergeRequestStateFields, &nodes); err != nil {
		return nil, err
	}

	out := map[int]PullState{}

	for _, mr := range nodes {
		n, err := strconv.Atoi(mr.IID)
		if err != nil {
			return nil, fmt.Errorf("glab graphql: merge request iid %q", mr.IID)
		}

		s := PullState{
			Title: mr.Title, URL: mr.WebURL, Status: Status(mr.State), Draft: mr.Draft, HeadSHA: mr.HeadSHA,
			MergedAt: timeOf(mr.MergedAt), ClosedAt: timeOf(mr.ClosedAt), UpdatedAt: timeOf(mr.UpdatedAt),
			Mergeable: mergeStatus(mr.Merge),
		}
		if mr.Approved {
			s.Decision = Approved
		}

		if mr.Pipeline != nil {
			s.Checks = pipelineState(mr.Pipeline.Status)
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

// StateChunk is how many requests one PullsState query names.
func (h Host) StateChunk() int {
	if h.glab() {
		return gitlabChunk
	}

	return commitsChunk
}

// rollupState reads GitHub's rollup of a commit's checks.
func rollupState(state string) string {
	switch strings.ToUpper(state) {
	case "SUCCESS":
		return Green
	case "FAILURE", "ERROR":
		return Red
	default:
		return Pending
	}
}

// mergeStatus reads GitLab's detailed merge status. One GitLab is still
// working out reads as unknown, so a request is not blocked and clean by turns.
func mergeStatus(s string) string {
	switch strings.ToLower(s) {
	case "checking", "unchecked", "preparing":
		return ""
	default:
		return mergeable("", "", s)
	}
}

// RateReset is when the host's limit on batched reads resets, zero where the
// host does not say: GitHub answers without counting the call, GitLab has no
// such read.
func (h Host) RateReset(ctx context.Context) (time.Time, error) {
	if h.glab() {
		return time.Time{}, nil
	}

	var limits struct {
		Resources struct {
			GraphQL struct {
				Remaining int   `json:"remaining"`
				Reset     int64 `json:"reset"`
			} `json:"graphql"`
		} `json:"resources"`
	}

	if err := h.decode(ctx, &limits, "api", "rate_limit"); err != nil {
		return time.Time{}, err
	}

	// calls left means a secondary limit, which names no time here
	if g := limits.Resources.GraphQL; g.Remaining == 0 && g.Reset > 0 {
		return time.Unix(g.Reset, 0), nil
	}

	return time.Time{}, nil
}
