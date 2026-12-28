package forge

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// The pull requests a host lists, in one shape for both CLIs. Heavy fields
// (commits, reviews, notes) are asked for only where a reader uses them.

// PRLimit caps each gh search. Reaching it is an error rather than a
// report silently missing the rest.
const PRLimit = 1000

// The gh field sets of a person's own requests and of other people's. A
// board's are the three parts PullsSince joins.
const (
	OwnFields     = "number,title,state,isDraft,headRefName,baseRefName,url,author,createdAt,updatedAt,mergedAt,changedFiles,mergeCommit"
	ForeignFields = "number,title,state,url,author,mergedAt,mergedBy"
)

// A PR is a pull or merge request as the host reported it.
type PR struct {
	Number    int
	Title     string
	URL       string
	Status    string // Open, Merged or Closed
	Draft     bool
	Empty     bool // no changes yet: no changed files on GitHub, no commits on GitLab
	Head      string
	HeadSHA   string
	Base      string
	Author    string
	Assignees []string
	Reviewers []string // reviewers requested and not yet heard from
	CreatedAt time.Time
	UpdatedAt time.Time
	MergedAt  time.Time // zero unless merged
	ClosedAt  time.Time // zero unless closed
	MergedBy  string
	Body      string
	Decision  string     // Approved, ChangesRequested, ReviewRequired or ""
	Mergeable string     // Clean, Conflicts, Blocked, Behind or ""
	Checks    string     // Green, Red, Pending or "" with none
	Commits   []PRCommit // the commits the host lists for it, where asked for
	MergeSHA  []string   // the merge and squash commits it landed as
	Landed    string     // the commit it landed as: gh's merge commit, else glab's squash, else its merge
	Fork      bool       // its branch lives in another repository, which origin does not have
	Reviews   []Review   // where asked for

	ForcePushes []ForcePush // the requester's own, where asked for
}

// A PRCommit is one commit a PR lists. A rebase merge lands it on the
// default branch under a new sha, keeping its author date and subject.
type PRCommit struct {
	SHA     string
	Subject string
	Message string // the whole message, trailers included
	Email   string // the author's email, as the commit records it
	At      time.Time
	Parents int // more than one is a merge, and 0 where the host's batch gives none
}

// A Review is one review event on a PR: a submitted review, an approval or
// a comment, by anyone.
type Review struct {
	Author string
	State  string // Approved, ChangesRequested, Commented or ""
	At     time.Time
}

// A ForcePush is one force-push to a PR: the head it replaced and the one
// it set.
type ForcePush struct {
	At     time.Time
	Before string
	After  string
	// SamePatches is whether every commit kept its patch, nil when git
	// cannot tell; the reader that owns the checkout fills it.
	SamePatches *bool
}

// CI is how the checks on a commit ended: Red when any failed, At the time
// of the last failure.
type CI struct {
	Red bool
	At  time.Time
}

// The vocabularies the host's words are read into.
const (
	Approved         = "approved"
	ChangesRequested = "changes_requested"
	ReviewRequired   = "review_required"
	Commented        = "commented"

	Clean     = "clean"
	Conflicts = "conflicts"
	Blocked   = "blocked"
	// Behind: the host will not merge it until its branch holds the target
	// (GitHub's require-up-to-date protection, GitLab's fast-forward merge)
	Behind = "behind"

	Green   = "green"
	Red     = "red"
	Pending = "pending"
)

// pull is the union of the two CLIs' request shapes, tagged for both.
type pull struct {
	Number       int       `json:"number"`
	IID          int       `json:"iid"`
	Title        string    `json:"title"`
	State        string    `json:"state"`
	URL          string    `json:"url"`
	WebURL       string    `json:"web_url"`
	IsDraft      bool      `json:"isDraft"`
	Draft        bool      `json:"draft"`
	HeadRefName  string    `json:"headRefName"`
	HeadRefOID   string    `json:"headRefOid"`
	SourceBranch string    `json:"source_branch"`
	SHA          string    `json:"sha"`
	BaseRefName  string    `json:"baseRefName"`
	TargetBranch string    `json:"target_branch"`
	CreatedAt    time.Time `json:"createdAt"`
	CreatedAtGL  time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updatedAt"`
	UpdatedAtGL  time.Time `json:"updated_at"`
	MergedAt     time.Time `json:"mergedAt"`
	MergedAtGL   time.Time `json:"merged_at"`
	ClosedAt     time.Time `json:"closedAt"`
	ClosedAtGL   time.Time `json:"closed_at"`
	ChangedFiles int       `json:"changedFiles"`
	MergeSHA     string    `json:"merge_commit_sha"`
	SquashSHA    string    `json:"squash_commit_sha"`
	Body         string    `json:"body"`
	Description  string    `json:"description"`

	IsCrossRepository bool `json:"isCrossRepository"`
	SourceProjectID   int  `json:"source_project_id"`
	TargetProjectID   int  `json:"target_project_id"`

	Author   user `json:"author"`
	MergedBy user `json:"mergedBy"`
	MergedGL user `json:"merged_by"`

	Assignees   []user `json:"assignees"`
	ReviewersGL []user `json:"reviewers"`

	ReviewRequests []struct {
		Login string `json:"login"`
		Name  string `json:"name"` // a team
	} `json:"reviewRequests"`

	ReviewDecision      string `json:"reviewDecision"`
	Mergeable           string `json:"mergeable"`
	MergeStateStatus    string `json:"mergeStateStatus"`
	DetailedMergeStatus string `json:"detailed_merge_status"`

	StatusCheckRollup []struct {
		Status     string `json:"status"`     // a check run: COMPLETED, IN_PROGRESS, QUEUED
		Conclusion string `json:"conclusion"` // a check run: SUCCESS, FAILURE, ...
		State      string `json:"state"`      // a status context: SUCCESS, FAILURE, PENDING, ERROR
	} `json:"statusCheckRollup"`

	// HeadCommit is GraphQL's last commit, for its rollup state alone
	HeadCommit struct {
		Nodes []struct {
			Commit struct {
				Rollup *struct {
					State string `json:"state"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`

	HeadPipeline *struct {
		Status string `json:"status"`
	} `json:"head_pipeline"`
	Pipeline *struct {
		Status string `json:"status"`
	} `json:"pipeline"`

	MergeCommit struct {
		OID string `json:"oid"`
	} `json:"mergeCommit"`

	Reviews []struct {
		Author      user      `json:"author"`
		State       string    `json:"state"`
		SubmittedAt time.Time `json:"submittedAt"`
	} `json:"reviews"`
}

type user struct {
	Login    string `json:"login"`
	Username string `json:"username"`
}

func (u user) name() string { return cmp.Or(u.Login, u.Username) }

func (p pull) number() int { return cmp.Or(p.Number, p.IID) }

func (p pull) pr() PR {
	out := PR{
		Number:    p.number(),
		Title:     p.Title,
		URL:       cmp.Or(p.URL, p.WebURL),
		Status:    Status(p.State),
		Draft:     p.IsDraft || p.Draft,
		Empty:     p.HeadRefName != "" && p.ChangedFiles == 0,
		Head:      cmp.Or(p.HeadRefName, p.SourceBranch),
		HeadSHA:   cmp.Or(p.HeadRefOID, p.SHA),
		Base:      cmp.Or(p.BaseRefName, p.TargetBranch),
		Author:    p.Author.name(),
		CreatedAt: cmp.Or(p.CreatedAt, p.CreatedAtGL),
		UpdatedAt: cmp.Or(p.UpdatedAt, p.UpdatedAtGL),
		MergedAt:  cmp.Or(p.MergedAt, p.MergedAtGL),
		ClosedAt:  cmp.Or(p.ClosedAt, p.ClosedAtGL),
		MergedBy:  cmp.Or(p.MergedBy.name(), p.MergedGL.name()),
		Body:      cmp.Or(p.Body, p.Description),
		Decision:  decision(p.ReviewDecision),
		Mergeable: mergeable(p.Mergeable, p.MergeStateStatus, p.DetailedMergeStatus),
		Checks:    p.checks(),
		Landed:    cmp.Or(p.MergeCommit.OID, p.SquashSHA, p.MergeSHA),
		Fork:      p.IsCrossRepository || p.SourceProjectID != p.TargetProjectID,
	}

	for _, sha := range []string{p.MergeCommit.OID, p.MergeSHA, p.SquashSHA} {
		if sha != "" {
			out.MergeSHA = append(out.MergeSHA, sha)
		}
	}

	for _, u := range p.Assignees {
		out.Assignees = append(out.Assignees, u.name())
	}

	for _, r := range p.ReviewRequests {
		out.Reviewers = append(out.Reviewers, cmp.Or(r.Login, r.Name))
	}

	for _, u := range p.ReviewersGL {
		out.Reviewers = append(out.Reviewers, u.name())
	}

	for _, r := range p.Reviews {
		out.Reviews = append(
			out.Reviews,
			Review{Author: r.Author.name(), State: reviewState(r.State), At: r.SubmittedAt},
		)
	}

	return out
}

// decision reads gh's reviewDecision; glab has none.
func decision(s string) string {
	switch strings.ToUpper(s) {
	case "APPROVED":
		return Approved
	case "CHANGES_REQUESTED":
		return ChangesRequested
	case "REVIEW_REQUIRED":
		return ReviewRequired
	default:
		return ""
	}
}

func reviewState(s string) string {
	switch strings.ToUpper(s) {
	case "APPROVED":
		return Approved
	case "CHANGES_REQUESTED":
		return ChangesRequested
	case "COMMENTED":
		return Commented
	default:
		return ""
	}
}

// mergeable reads gh's two fields or glab's one into Clean, Conflicts,
// Blocked, Behind or "" for unknown.
func mergeable(gh, ghState, gl string) string {
	switch strings.ToUpper(gh) {
	case "CONFLICTING":
		return Conflicts
	case "MERGEABLE":
		switch strings.ToUpper(ghState) {
		case "CLEAN", "HAS_HOOKS", "UNSTABLE":
			return Clean
		case "DIRTY":
			return Conflicts
		case "BEHIND":
			return Behind
		case "BLOCKED", "DRAFT":
			return Blocked
		default:
			return Clean
		}
	}

	switch strings.ToLower(gl) {
	case "mergeable":
		return Clean
	case "conflict":
		return Conflicts
	case "need_rebase":
		return Behind
	case "":
		return ""
	default:
		return Blocked
	}
}

// checks is the rollup of a request's checks: gh lists each run and
// status context, glab the head pipeline.
func (p pull) checks() string {
	if pl := cmp.Or(p.HeadPipeline, p.Pipeline); pl != nil {
		return pipelineState(pl.Status)
	}

	if n := p.HeadCommit.Nodes; len(n) > 0 && n[0].Commit.Rollup != nil {
		switch strings.ToUpper(n[0].Commit.Rollup.State) {
		case "SUCCESS":
			return Green
		case "FAILURE", "ERROR":
			return Red
		default:
			return Pending
		}
	}

	out := ""

	for _, c := range p.StatusCheckRollup {
		state := strings.ToUpper(cmp.Or(c.Conclusion, c.State))

		switch {
		case c.Status != "" && !strings.EqualFold(c.Status, "COMPLETED"), state == "PENDING", state == "":
			if out != Red {
				out = Pending
			}
		case state == "FAILURE",
			state == "ERROR",
			state == "TIMED_OUT",
			state == "CANCELLED",
			state == "STARTUP_FAILURE":
			out = Red
		default:
			if out == "" {
				out = Green
			}
		}
	}

	return out
}

// Pulls is every request a person's standup needs: their own, and others'
// they reviewed or merged since since. The own requests' commits and
// force-pushes are PullDetail's, read only for the ones the report shows.
func (h Host) Pulls(ctx context.Context, login string, since time.Time) ([]PR, error) {
	if h.glab() {
		return h.standupMRs(ctx, login, since)
	}

	stamp := since.UTC().Format(time.RFC3339)

	own, err := h.SearchPRs(ctx, "author:"+login+" updated:>="+stamp, OwnFields)
	if err != nil {
		return nil, err
	}

	reviewed, err := h.SearchPRs(ctx, "reviewed-by:"+login+" updated:>="+stamp, ForeignFields+",reviews")
	if err != nil {
		return nil, err
	}

	merged, err := h.SearchPRs(ctx, "is:merged merged:>="+stamp, ForeignFields)
	if err != nil {
		return nil, err
	}

	return append(own, foreignPulls(login, reviewed, merged)...), nil
}

// DetailParallel is how many requests PullDetail reads at once.
const DetailParallel = 8

// PullDetail fills the commits and force-pushes of the user's own requests,
// a few at a time. Each entry of the result is that request's failure, or nil
// where it read. One failure leaves the others read.
func (h Host) PullDetail(ctx context.Context, prs []*PR, login string, since time.Time) []error {
	errs := make([]error, len(prs))
	sem := make(chan struct{}, DetailParallel)

	var wg sync.WaitGroup

	for i, p := range prs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			errs[i] = h.pullDetail(ctx, p, login, since)
		})
	}

	wg.Wait()

	return errs
}

func (h Host) pullDetail(ctx context.Context, p *PR, login string, since time.Time) error {
	commits, err := h.PullCommits(ctx, p.Number)
	if err != nil {
		return err
	}

	var pushes []ForcePush

	if h.glab() {
		pushes, err = h.MRForcePushes(ctx, p.Number, since)
	} else {
		pushes, err = h.PRForcePushes(ctx, p.Number, login)
	}

	if err != nil {
		return err
	}

	p.Commits, p.ForcePushes = commits, pushes

	if h.glab() {
		p.Empty = len(commits) == 0
	}

	return nil
}

// The parts a board's list is read in on GitHub, joined by request number.
// The checks and the mergeability each cost about as much as every other
// field together, so one list with all of them takes the sum.
const (
	boardLightFields = "number,title,state,isDraft,headRefName,baseRefName,headRefOid,url,author,assignees," +
		"reviewRequests,reviews,reviewDecision,createdAt,updatedAt,mergedAt,mergedBy,closedAt,body,mergeCommit"
	boardCheckFields = "number,statusCheckRollup"
	boardMergeFields = "number,mergeable,mergeStateStatus"
)

// PullsSince is what a board reads: every open request, and every one
// merged since since, each with the board's fields and no commits. The lists
// run at once. Mergeability is not asked of a merged request, which no
// stage rule reads it for.
func (h Host) PullsSince(ctx context.Context, since time.Time) ([]PR, error) {
	return h.PullsSinceEarly(ctx, since, nil)
}

// PullsSinceEarly is PullsSince, and calls early once with the open requests
// and once with the merged ones, in either order. Each call comes as soon as
// that list's plain fields are in, before its checks and mergeability, so a
// caller's reads per request can start beside those. early runs on the
// read's goroutines, and a read that fails may have called it.
func (h Host) PullsSinceEarly(ctx context.Context, since time.Time, early func(part []PR)) ([]PR, error) {
	stamp := since.UTC().Format(time.RFC3339)

	if early == nil {
		early = func([]PR) {}
	}

	if h.glab() {
		var (
			open, merged []PR
			errs         [2]error
			wg           sync.WaitGroup
		)

		wg.Go(func() {
			if open, errs[0] = h.listMRs(ctx, url.Values{"state": {"opened"}, "per_page": {"100"}}); errs[0] == nil {
				early(open)
			}
		})
		wg.Go(func() {
			merged, errs[1] = h.listMRs(ctx, url.Values{
				"state": {"merged"}, "updated_after": {stamp}, "per_page": {"100"},
			})
			merged = slices.DeleteFunc(merged, func(p PR) bool { return p.MergedAt.Before(since) })

			if errs[1] == nil {
				early(merged)
			}
		})
		wg.Wait()

		if err := cmp.Or(errs[0], errs[1]); err != nil {
			return nil, err
		}

		return append(open, merged...), nil
	}

	// the first part of each list decides which requests exist
	parts := []struct{ query, fields string }{
		{"is:open", boardLightFields},
		{"is:open", boardCheckFields},
		{"is:open", boardMergeFields},
		{"is:merged merged:>=" + stamp, boardLightFields},
		{"is:merged merged:>=" + stamp, boardCheckFields},
	}

	found := make([][]pull, len(parts))
	errs := make([]error, len(parts))

	var wg sync.WaitGroup

	for i, p := range parts {
		wg.Go(func() {
			found[i], errs[i] = h.searchPulls(ctx, p.query, p.fields)

			if errs[i] == nil && p.fields == boardLightFields {
				early(joinPulls(found[i], nil, nil))
			}
		})
	}

	wg.Wait()

	// a failed part fails the read: an empty checks field would read as no
	// checks. The first in list order is reported, so the error is stable
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}

	return append(joinPulls(found[0], found[1], found[2]), joinPulls(found[3], found[4], nil)...), nil
}

// joinPulls is light with each request's checks and mergeability from the
// other parts. A request another part lacks, because it changed between the
// calls, keeps that field empty.
func joinPulls(light, checks, merge []pull) []PR {
	byNumber := func(part []pull) map[int]pull {
		m := make(map[int]pull, len(part))
		for _, p := range part {
			m[p.Number] = p
		}

		return m
	}

	c, m := byNumber(checks), byNumber(merge)
	out := make([]PR, 0, len(light))

	for _, p := range light {
		p.StatusCheckRollup = c[p.Number].StatusCheckRollup
		p.Mergeable, p.MergeStateStatus = m[p.Number].Mergeable, m[p.Number].MergeStateStatus
		out = append(out, p.pr())
	}

	return out
}

// HeadFields are what the janitor and the watcher read of a branch's requests.
// The title and body carry the state block, which says what head they describe.
const HeadFields = "number,title,state,headRefName,headRefOid,baseRefName,url,author,createdAt,mergedAt,closedAt," +
	"mergeable,mergeStateStatus,body"

// PullsByHead is every request whose head is branch, in any state, newest
// first. A branch can carry several: one closed, then another opened.
func (h Host) PullsByHead(ctx context.Context, branch string) ([]PR, error) {
	var out []PR

	if h.glab() {
		var err error
		if out, err = h.listMRs(ctx, url.Values{
			"source_branch": {branch}, "state": {"all"}, "per_page": {"100"},
		}); err != nil {
			return nil, err
		}
	} else {
		var found []pull
		if err := h.decode(ctx, &found, "pr", "list", "--head", branch, "--state", "all",
			"--json", HeadFields, "--limit", "100"); err != nil {
			return nil, err
		}

		for _, p := range found {
			out = append(out, p.pr())
		}
	}

	slices.SortStableFunc(out, func(a, b PR) int { return b.CreatedAt.Compare(a.CreatedAt) })

	return out, nil
}

// Deciding is the request that decides a head: an open one when any is,
// else the newest. prs is newest first, as PullsByHead returns it.
func Deciding(prs []PR) (PR, bool) {
	for _, p := range prs {
		if p.Status == Open {
			return p, true
		}
	}

	if len(prs) == 0 {
		return PR{}, false
	}

	return prs[0], true
}

// DecidingPull is the request that decides branch, by Deciding.
func (h Host) DecidingPull(ctx context.Context, branch string) (PR, bool, error) {
	prs, err := h.PullsByHead(ctx, branch)
	if err != nil {
		return PR{}, false, err
	}

	p, ok := Deciding(prs)

	return p, ok, nil
}

// BranchPR is the request that decides branch (DecidingPull), read in full
// by its number, and ErrNotFound for none. It never looks up by branch name,
// because glab's finds only an open MR and a merged one would read as missing.
func (h Host) BranchPR(ctx context.Context, branch string) (PR, error) {
	p, ok, err := h.DecidingPull(ctx, branch)

	switch {
	case err != nil:
		return PR{}, err
	case !ok:
		return PR{}, fmt.Errorf("%w: no request has %s as its head", ErrNotFound, branch)
	}

	return h.PR(ctx, strconv.Itoa(p.Number))
}

// DefaultBranchName is the repo's default branch as the host has it.
func (h Host) DefaultBranchName(ctx context.Context) (string, error) {
	var repo struct {
		DefaultBranchRef struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
		DefaultBranch string `json:"default_branch"`
	}

	err := h.decode(ctx, &repo, h.pick(
		[]string{"repo", "view", "--json", "defaultBranchRef"},
		[]string{"repo", "view", "-F", "json"},
	)...)
	if err != nil {
		return "", err
	}

	name := cmp.Or(repo.DefaultBranchRef.Name, repo.DefaultBranch)
	if name == "" {
		return "", fmt.Errorf("%s returned no default branch", h.Name)
	}

	return name, nil
}

// PullCommits is the commits a request lists, one call per request: asked
// for inside the list query, gh's GraphQL refuses a node count past its
// limit.
func (h Host) PullCommits(ctx context.Context, number int) ([]PRCommit, error) {
	path := h.pick(
		[]string{fmt.Sprintf("repos/{owner}/{repo}/pulls/%d/commits?per_page=100", number)},
		[]string{fmt.Sprintf("projects/:fullpath/merge_requests/%d/commits?per_page=100", number)},
	)[0]

	commits, err := decodePages[struct {
		SHA     string `json:"sha"`
		Parents []struct {
			SHA string `json:"sha"`
		} `json:"parents"`
		Commit struct {
			Message string `json:"message"`
			Author  struct {
				Email string    `json:"email"`
				Date  time.Time `json:"date"`
			} `json:"author"`
		} `json:"commit"`

		ID           string    `json:"id"`
		Title        string    `json:"title"`
		Message      string    `json:"message"`
		AuthorEmail  string    `json:"author_email"`
		AuthoredDate time.Time `json:"authored_date"`
		ParentIDs    []string  `json:"parent_ids"`
	}](ctx, h, path)
	if err != nil {
		return nil, err
	}

	out := make([]PRCommit, 0, len(commits))

	for _, c := range commits {
		message := cmp.Or(c.Commit.Message, c.Message, c.Title)
		subject := textx.FirstLine(message)
		out = append(out, PRCommit{
			SHA: cmp.Or(
				c.SHA,
				c.ID,
			),
			Subject: subject,
			Message: message,
			Email:   cmp.Or(c.Commit.Author.Email, c.AuthorEmail),
			At:      cmp.Or(c.Commit.Author.Date, c.AuthoredDate),
			Parents: max(len(c.Parents), len(c.ParentIDs)),
		})
	}

	return out, nil
}

// SearchPRs is one `gh pr list --search` with the fields named.
func (h Host) SearchPRs(ctx context.Context, query, fields string) ([]PR, error) {
	found, err := h.searchPulls(ctx, query, fields)
	if err != nil {
		return nil, err
	}

	out := make([]PR, 0, len(found))
	for _, p := range found {
		out = append(out, p.pr())
	}

	return out, nil
}

func (h Host) searchPulls(ctx context.Context, query, fields string) ([]pull, error) {
	var found []pull

	err := h.decode(ctx, &found, "pr", "list", "--state", "all", "--search", query,
		"--json", fields, "--limit", strconv.Itoa(PRLimit))
	if err != nil {
		return nil, err
	}

	if len(found) >= PRLimit {
		return nil, fmt.Errorf("gh found %d or more pull requests for %q: use a later --since", PRLimit, query)
	}

	return found, nil
}

// foreignPulls merges the reviewed and merged lists into one entry per
// request, the user's own dropped: their own query read those in full.
func foreignPulls(login string, reviewed, merged []PR) []PR {
	var out []PR

	index := map[int]int{}

	for _, p := range append(reviewed, merged...) {
		if SameLogin(login, p.Author) {
			continue
		}

		if i, ok := index[p.Number]; ok {
			out[i].Reviews = append(out[i].Reviews, p.Reviews...)
			out[i].MergedBy = cmp.Or(out[i].MergedBy, p.MergedBy)
			out[i].MergedAt = cmp.Or(out[i].MergedAt, p.MergedAt)

			continue
		}

		index[p.Number] = len(out)
		out = append(out, p)
	}

	return out
}

// listMRs is one page walk of the MR list API with the query given.
func (h Host) listMRs(ctx context.Context, q url.Values) ([]PR, error) {
	found, err := decodePages[pull](ctx, h, "projects/:fullpath/merge_requests?"+q.Encode())
	if err != nil {
		return nil, err
	}

	out := make([]PR, 0, len(found))
	for _, p := range found {
		out = append(out, p.pr())
	}

	return out, nil
}

// standupMRs is Pulls on GitLab: the MR list API filters by author, reviewer
// and update time where glab mr list cannot. A reviewer's part comes from the
// notes, which carry the time the list's reviewers field lacks.
func (h Host) standupMRs(ctx context.Context, login string, since time.Time) ([]PR, error) {
	list := func(filter string) ([]PR, error) {
		q := url.Values{"state": {"all"}, "updated_after": {since.UTC().Format(time.RFC3339)}, "per_page": {"100"}}
		k, v, _ := strings.Cut(filter, "=")
		q.Set(k, v)

		return h.listMRs(ctx, q)
	}

	own, err := list("author_username=" + login)
	if err != nil {
		return nil, err
	}

	asReviewer, err := list("reviewer_username=" + login)
	if err != nil {
		return nil, err
	}

	merged, err := list("state=merged")
	if err != nil {
		return nil, err
	}

	foreign := foreignPulls(login, asReviewer, merged)

	for i, p := range foreign {
		if !slices.ContainsFunc(asReviewer, func(r PR) bool { return r.Number == p.Number }) {
			continue
		}

		reviews, err := h.MRReviews(ctx, p.Number)
		if err != nil {
			return nil, err
		}

		foreign[i].Reviews = reviews
	}

	return append(own, foreign...), nil
}

// MRReviews is the notes that count as reviewing: any plain comment, and
// the system note an approval leaves.
func (h Host) MRReviews(ctx context.Context, iid int) ([]Review, error) {
	type note struct {
		Body      string    `json:"body"`
		System    bool      `json:"system"`
		CreatedAt time.Time `json:"created_at"`
		Author    user      `json:"author"`
	}

	notes, err := decodePages[note](ctx, h, fmt.Sprintf("projects/:fullpath/merge_requests/%d/notes?per_page=100", iid))
	if err != nil {
		return nil, err
	}

	var out []Review

	for _, n := range notes {
		if n.System && !strings.HasPrefix(n.Body, "approved this merge request") {
			continue
		}

		state := Commented
		if n.System {
			state = Approved
		}

		out = append(out, Review{Author: n.Author.name(), State: state, At: n.CreatedAt})
	}

	return out, nil
}

// PullDiff is the request's diff as the host has it: what was pushed, not
// what a checkout holds.
func (h Host) PullDiff(ctx context.Context, number int) (string, error) {
	n := strconv.Itoa(number)

	return h.run(ctx, h.pick([]string{"pr", "diff", n}, []string{"mr", "diff", n})...)
}

// A Comment is one plain comment on a request, oldest first.
type Comment struct {
	Author string
	Body   string
	At     time.Time
}

// PullComments is the request's conversation; GitLab's system notes (pushes,
// approvals, label changes) are events, not comments, and are left out.
func (h Host) PullComments(ctx context.Context, number int) ([]Comment, error) {
	type note struct {
		Body      string    `json:"body"`
		System    bool      `json:"system"`
		CreatedAt time.Time `json:"createdAt"`
		CreatedGL time.Time `json:"created_at"`
		Author    user      `json:"author"`
	}

	var notes []note

	if h.glab() {
		var err error
		if notes, err = decodePages[note](ctx, h,
			fmt.Sprintf("projects/:fullpath/merge_requests/%d/notes?sort=asc&per_page=100", number)); err != nil {
			return nil, err
		}
	} else {
		var p struct {
			Comments []note `json:"comments"`
		}
		if err := h.decode(ctx, &p, "pr", "view", strconv.Itoa(number), "--json", "comments"); err != nil {
			return nil, err
		}

		notes = p.Comments
	}

	out := make([]Comment, 0, len(notes))

	for _, n := range notes {
		if !n.System {
			out = append(out, Comment{Author: n.Author.name(), Body: n.Body, At: cmp.Or(n.CreatedAt, n.CreatedGL)})
		}
	}

	return out, nil
}

// ForcePushesQuery is the GraphQL that lists a PR's force-pushes.
const ForcePushesQuery = "query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) " +
	"{ pullRequest(number: $number) { timelineItems(last: 100, itemTypes: [HEAD_REF_FORCE_PUSHED_EVENT]) " +
	"{ nodes { ... on HeadRefForcePushedEvent { createdAt actor { login } beforeCommit { oid } afterCommit { oid } } } } } } }"

// PRForcePushes is the force-pushes the user made to a PR, the last 100:
// GitHub records each with the head before and after.
func (h Host) PRForcePushes(ctx context.Context, number int, login string) ([]ForcePush, error) {
	var payload struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					TimelineItems struct {
						Nodes []struct {
							CreatedAt    time.Time `json:"createdAt"`
							Actor        user      `json:"actor"`
							BeforeCommit struct {
								OID string `json:"oid"`
							} `json:"beforeCommit"`
							AfterCommit struct {
								OID string `json:"oid"`
							} `json:"afterCommit"`
						} `json:"nodes"`
					} `json:"timelineItems"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}

	err := h.decode(ctx, &payload, "api", "graphql", "-f", "query="+ForcePushesQuery,
		"-F", "owner={owner}", "-F", "name={repo}", "-F", "number="+strconv.Itoa(number))
	if err != nil {
		return nil, err
	}

	var out []ForcePush

	for _, n := range payload.Data.Repository.PullRequest.TimelineItems.Nodes {
		if !SameLogin(login, n.Actor.name()) {
			continue
		}

		out = append(out, ForcePush{At: n.CreatedAt, Before: n.BeforeCommit.OID, After: n.AfterCommit.OID})
	}

	return out, nil
}

// MRForcePushes reads GitLab's MR versions, one per push, since the time:
// a version whose previous head is not its ancestor replaced commits. GitLab
// records no pusher, so on the user's own MR each counts as theirs.
func (h Host) MRForcePushes(ctx context.Context, iid int, since time.Time) ([]ForcePush, error) {
	type version struct {
		Head      string    `json:"head_commit_sha"`
		CreatedAt time.Time `json:"created_at"`
	}

	versions, err := decodePages[version](
		ctx,
		h,
		fmt.Sprintf("projects/:fullpath/merge_requests/%d/versions?per_page=100", iid),
	)
	if err != nil {
		return nil, err
	}

	slices.SortStableFunc(versions, func(a, b version) int { return a.CreatedAt.Compare(b.CreatedAt) })

	var out []ForcePush

	for i := 1; i < len(versions); i++ {
		prev, cur := versions[i-1], versions[i]
		if cur.CreatedAt.Before(since) {
			continue
		}

		// display only: a head git cannot place lists as a force push
		if ff, _ := gitx.IsAncestor(ctx, h.Dir, prev.Head, cur.Head); ff {
			continue
		}

		out = append(out, ForcePush{At: cur.CreatedAt, Before: prev.Head, After: cur.Head})
	}

	return out, nil
}
