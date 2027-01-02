package forge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amberpixels/f10/cli/internal/textx"
)

// The reads a board makes of many requests at once: a query per batch of
// requests, where a call per request costs a busy repository a process each.

// batchParallel bounds the per-request reads a batch falls back to.
const batchParallel = 8

// The requests one GraphQL query names. An inline review nests deeper, so
// fewer fit under GitHub's node limit.
const (
	commitsChunk = 50
	commentChunk = 20
	inlineChunk  = 10
	gitlabChunk  = 10
)

// PullsCommits is PullCommits for many requests: one GraphQL query per
// commitsChunk on GitHub and per gitlabChunk on GitLab. A query that fails
// is read again in two halves. A request with more commits than a page
// holds, and every request of a GitLab query that still failed, is read
// alone. A request that failed is in the errors and not in the commits.
// GitLab's GraphQL gives a commit no parents, so Parents is 0 from its batch.
func (h Host) PullsCommits(ctx context.Context, numbers []int) (map[int][]PRCommit, map[int]error) {
	out, errs := map[int][]PRCommit{}, map[int]error{}

	var (
		mu    sync.Mutex
		alone []int
	)

	read, size := h.commitsOf, commitsChunk
	if h.glab() {
		read, size = h.mergeRequestCommits, gitlabChunk
	}

	eachChunk(numbers, size, func(chunk []int) {
		halved(chunk, func(part []int) error {
			found, cut, err := read(ctx, part)
			if err != nil {
				return err
			}

			mu.Lock()
			defer mu.Unlock()

			for _, n := range part {
				if slices.Contains(cut, n) {
					alone = append(alone, n)
				} else {
					out[n] = found[n]
				}
			}

			return nil
		}, func(n int, err error) {
			mu.Lock()
			defer mu.Unlock()

			// GitLab's batch is newer than its read per request, which
			// stands in for it
			if h.glab() {
				alone = append(alone, n)
			} else {
				errs[n] = err
			}
		})
	})

	eachParallel(alone, func(n int) {
		commits, err := h.PullCommits(ctx, n)

		mu.Lock()
		defer mu.Unlock()

		if err != nil {
			errs[n] = err
		} else {
			out[n] = commits
		}
	})

	return out, errs
}

// commitsOf reads the commits of each request in one query. cut names the
// requests whose list the page cut off.
func (h Host) commitsOf(ctx context.Context, numbers []int) (map[int][]PRCommit, []int, error) {
	const fields = "commits(first: 100) { totalCount nodes { commit " +
		"{ oid message authoredDate author { email } parents { totalCount } } } }"

	var payload struct {
		Data struct {
			Repository map[string]struct {
				Commits struct {
					TotalCount int `json:"totalCount"`
					Nodes      []struct {
						Commit struct {
							OID          string    `json:"oid"`
							Message      string    `json:"message"`
							AuthoredDate time.Time `json:"authoredDate"`
							Author       struct {
								Email string `json:"email"`
							} `json:"author"`
							Parents struct {
								TotalCount int `json:"totalCount"`
							} `json:"parents"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"repository"`
		} `json:"data"`
	}

	if err := h.decode(ctx, &payload, pullsQuery(numbers, fields, "")...); err != nil {
		return nil, nil, err
	}

	out := map[int][]PRCommit{}

	var cut []int

	for _, n := range numbers {
		c := payload.Data.Repository[pullAlias(n)].Commits
		if c.TotalCount > len(c.Nodes) {
			cut = append(cut, n)

			continue
		}

		commits := make([]PRCommit, 0, len(c.Nodes))
		for _, node := range c.Nodes {
			commits = append(commits, PRCommit{
				SHA:     node.Commit.OID,
				Subject: textx.FirstLine(node.Commit.Message),
				Message: node.Commit.Message,
				Email:   node.Commit.Author.Email,
				At:      node.Commit.AuthoredDate,
				Parents: node.Commit.Parents.TotalCount,
			})
		}

		out[n] = commits
	}

	return out, cut, nil
}

// mergeRequestCommits is commitsOf on GitLab.
func (h Host) mergeRequestCommits(ctx context.Context, numbers []int) (map[int][]PRCommit, []int, error) {
	const fields = "iid commits(first: 100) { pageInfo { hasNextPage } " +
		"nodes { sha title message authoredDate authorEmail } }"

	var nodes []struct {
		IID     string `json:"iid"`
		Commits struct {
			PageInfo glPage `json:"pageInfo"`
			Nodes    []struct {
				SHA          string    `json:"sha"`
				Title        string    `json:"title"`
				Message      string    `json:"message"`
				AuthoredDate time.Time `json:"authoredDate"`
				AuthorEmail  string    `json:"authorEmail"`
			} `json:"nodes"`
		} `json:"commits"`
	}

	if _, err := h.mergeRequestsQuery(ctx, numbers, fields, &nodes); err != nil {
		return nil, nil, err
	}

	out := map[int][]PRCommit{}

	for _, mr := range nodes {
		n, err := strconv.Atoi(mr.IID)
		if err != nil {
			return nil, nil, fmt.Errorf("glab graphql: merge request iid %q", mr.IID)
		}

		if mr.Commits.PageInfo.HasNextPage {
			continue
		}

		commits := make([]PRCommit, 0, len(mr.Commits.Nodes))

		for _, c := range mr.Commits.Nodes {
			message := cmp.Or(c.Message, c.Title)
			commits = append(commits, PRCommit{
				SHA:     c.SHA,
				Subject: textx.FirstLine(message),
				Message: message,
				Email:   c.AuthorEmail,
				At:      c.AuthoredDate,
			})
		}

		out[n] = commits
	}

	// one the answer lacks, or whose page was cut, is read alone
	var cut []int

	for _, n := range numbers {
		if _, ok := out[n]; !ok {
			cut = append(cut, n)
		}
	}

	return out, cut, nil
}

// mergeRequestsQuery reads fields of the merge requests numbers names into
// nodes, and returns the signed-in user. A GraphQL error arrives in a 200,
// so it is read here and fails the query.
func (h Host) mergeRequestsQuery(ctx context.Context, numbers []int, fields string, nodes any) (string, error) {
	path, err := h.projectPath(ctx)
	if err != nil {
		return "", err
	}

	iids := make([]string, 0, len(numbers))
	for _, n := range numbers {
		iids = append(iids, strconv.Itoa(n))
	}

	list, err := json.Marshal(iids)
	if err != nil {
		return "", err
	}

	query := "query($path: ID!) { currentUser { username } project(fullPath: $path) { mergeRequests(iids: " +
		string(list) + ", first: " + strconv.Itoa(len(iids)) + ") { nodes { " + fields + " } } } }"

	var payload struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
		Data struct {
			CurrentUser struct {
				Username string `json:"username"`
			} `json:"currentUser"`
			Project *struct {
				MergeRequests struct {
					Nodes json.RawMessage `json:"nodes"`
				} `json:"mergeRequests"`
			} `json:"project"`
		} `json:"data"`
	}

	if err := h.decode(ctx, &payload, "api", "graphql", "-f", "query="+query, "-f", "path="+path); err != nil {
		return "", err
	}

	if len(payload.Errors) > 0 {
		return "", errors.New("glab graphql: " + payload.Errors[0].Message)
	}

	if payload.Data.Project == nil {
		return "", errors.New("glab graphql: no project " + path)
	}

	if err := json.Unmarshal(payload.Data.Project.MergeRequests.Nodes, nodes); err != nil {
		return "", fmt.Errorf("parsing glab output: %w", err)
	}

	return payload.Data.CurrentUser.Username, nil
}

func pullAlias(n int) string { return "p" + strconv.Itoa(n) }

// pullsQuery is the gh call reading fields of every request numbers names,
// each under its alias, with top beside the repository.
func pullsQuery(numbers []int, fields, top string) []string {
	var b strings.Builder

	b.WriteString("query($owner: String!, $name: String!) { " + top + "repository(owner: $owner, name: $name) {")

	for _, n := range numbers {
		fmt.Fprintf(&b, " %s: pullRequest(number: %d) { %s }", pullAlias(n), n, fields)
	}

	b.WriteString(" } }")

	return []string{"api", "graphql", "-f", "query=" + b.String(), "-F", "owner={owner}", "-F", "name={repo}"}
}

// eachChunk runs run over numbers in chunks of size, all at once.
func eachChunk(numbers []int, size int, run func(chunk []int)) {
	var wg sync.WaitGroup

	for chunk := range slices.Chunk(numbers, size) {
		wg.Go(func() { run(chunk) })
	}

	wg.Wait()
}

// halved reads chunk, and after a failure reads each half of it once more,
// so one failed query costs at most half the requests it named. failed gets
// each request of a read that failed for good.
func halved(chunk []int, read func(part []int) error, failed func(n int, err error)) {
	err := read(chunk)
	if err == nil {
		return
	}

	parts := [][]int{chunk}
	// a rate limit refuses the halves too, and each try counts against it.
	// An ended context lets neither start
	ended := errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
	if len(chunk) > 1 && !ended && !errors.Is(err, ErrRateLimited) {
		parts = [][]int{chunk[:len(chunk)/2], chunk[len(chunk)/2:]}
	}

	for _, part := range parts {
		if len(parts) > 1 {
			if err = read(part); err == nil {
				continue
			}
		}

		for _, n := range part {
			failed(n, err)
		}
	}
}

// eachParallel runs run for each number, batchParallel at a time.
func eachParallel(numbers []int, run func(n int)) {
	sem := make(chan struct{}, batchParallel)

	var wg sync.WaitGroup

	for _, n := range numbers {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			run(n)
		})
	}

	wg.Wait()
}

// A ReviewNeed is what a batch loads of each request: the notes of one
// arrival kind, so the query asks for nothing the reviewer never reads.
type ReviewNeed struct {
	Comments bool
	Inline   bool
	Check    bool
}

// loadedReviews is a request's notes as a batch read them, every author's.
type loadedReviews struct {
	hasComments, hasInline, hasChecks bool

	comments    []Note
	inline      []Note       // gh: each review, its comments folded in
	discussions []discussion // glab: folded for the reviewer on each read
	checks      []Note
	threads     []reviewThread

	// reactions is every reaction by the comment it sits on. GitLab's carry
	// no time, so there they only say whether a login reacted at all.
	reactions map[string][]reaction
}

type reaction struct {
	content string
	login   string
	at      time.Time
}

// wanted is the notes whose author want accepts.
func wanted(notes []Note, want func(author string) bool) []Note {
	var out []Note

	for _, n := range notes {
		if want(n.Author) {
			out = append(out, n)
		}
	}

	return out
}

// reactionKey is where n's reactions are kept: an issue comment and a
// review's comment number apart.
func reactionKey(n Note) string {
	if n.Inline {
		return "inline/" + n.CommentID
	}

	return "comment/" + n.ID
}

// fresh answers FreshReactions from what a batch loaded. ok is false when
// the host must be asked. GitLab's reactions carry no time, so a note the
// viewer reacted to is confirmed there, and one with none is settled here.
func (l *loadedReviews) fresh(h Host, viewer string, n Note) (map[string]bool, bool) {
	if l == nil || n.Inline && !l.hasInline || !n.Inline && !l.hasComments {
		return nil, false
	}

	fresh := map[string]bool{}

	for _, re := range l.reactions[reactionKey(n)] {
		if !SameLogin(viewer, re.login) {
			continue
		}

		if h.glab() {
			return nil, false
		}

		if !re.at.Before(n.UpdatedAt) {
			fresh[re.content] = true
		}
	}

	return fresh, true
}

// OpenReviewsOf is OpenReviews for many requests, each with what need names
// already loaded, a query per batch of them. A batch that fails is read
// again in two halves. A request whose lists a page cut off, and every
// request of a GitLab batch that still failed, is opened alone as
// OpenReviews does. A request that failed is in the errors only.
func (h Host) OpenReviewsOf(ctx context.Context, numbers []int, need ReviewNeed) (map[int]*ReviewPR, map[int]error) {
	out, errs := map[int]*ReviewPR{}, map[int]error{}

	var (
		mu    sync.Mutex
		alone []int
	)

	size := commentChunk
	if need.Inline {
		size = inlineChunk
	}

	load := h.loadPulls

	switch {
	case h.glab() && need.Check:
		// a job's text is its log, which no batch carries
		alone, numbers = numbers, nil
	case h.glab():
		size, load = gitlabChunk, h.loadMergeRequests
	}

	eachChunk(numbers, size, func(chunk []int) {
		halved(chunk, func(part []int) error {
			found, err := load(ctx, part, need)
			if err != nil {
				return err
			}

			mu.Lock()
			defer mu.Unlock()

			for _, n := range part {
				if p := found[n]; p != nil {
					out[n] = p
				} else {
					alone = append(alone, n)
				}
			}

			return nil
		}, func(n int, err error) {
			mu.Lock()
			defer mu.Unlock()

			if h.glab() {
				alone = append(alone, n)
			} else {
				errs[n] = err
			}
		})
	})

	eachParallel(alone, func(n int) {
		p, err := h.OpenReviews(ctx, strconv.Itoa(n))

		mu.Lock()
		defer mu.Unlock()

		if err != nil {
			errs[n] = err
		} else {
			out[n] = p
		}
	})

	return out, errs
}

// bigID reads an id GraphQL writes as a number or, past 32 bits, a string.
type bigID string

func (id *bigID) UnmarshalJSON(data []byte) error {
	*id = bigID(strings.Trim(string(data), `"`))
	if *id == "null" {
		*id = ""
	}

	return nil
}

// tailID is the id REST knows a GitLab global id by: its last segment.
func tailID(gid string) string { return gid[strings.LastIndex(gid, "/")+1:] }

type actor struct {
	Typename string `json:"__typename"`
	Login    string `json:"login"`
	Username string `json:"username"`
}

// name is the login as REST spells it: GraphQL drops a bot's `[bot]`.
func (a actor) name() string {
	if a.Typename == "Bot" && a.Login != "" {
		return a.Login + "[bot]"
	}

	return cmp.Or(a.Login, a.Username)
}

// The reactions GraphQL names in capitals, as REST spells them.
var reactionContent = map[string]string{
	"THUMBS_UP": "+1", "THUMBS_DOWN": "-1", "LAUGH": "laugh", "HOORAY": "hooray",
	"CONFUSED": "confused", "HEART": "heart", "ROCKET": "rocket", "EYES": "eyes",
}

type reactionNodes struct {
	TotalCount int `json:"totalCount"`
	Nodes      []struct {
		Content   string    `json:"content"`
		Name      string    `json:"name"` // glab's award emoji
		CreatedAt time.Time `json:"createdAt"`
		User      actor     `json:"user"`
	} `json:"nodes"`
}

func (r reactionNodes) cut() bool { return r.TotalCount > len(r.Nodes) }

func (r reactionNodes) list() []reaction {
	out := make([]reaction, 0, len(r.Nodes))
	for _, n := range r.Nodes {
		out = append(out, reaction{
			content: cmp.Or(reactionContent[n.Content], n.Name, strings.ToLower(n.Content)),
			login:   n.User.name(),
			at:      n.CreatedAt,
		})
	}

	return out
}

const (
	ghReactions = "reactions(first: 50) { totalCount nodes { content createdAt user { login } } }"

	ghPullFields = "number url headRefOid commits(first: 100) " +
		"{ totalCount pageInfo { endCursor } nodes { commit { oid committedDate } } }"

	ghCommentFields = " comments(first: 100) { totalCount nodes { fullDatabaseId url body createdAt updatedAt " +
		"author { __typename login } " + ghReactions + " } }"

	// a reaction lands on a review's first comment, so only that one's are read
	ghInlineFields = " reviews(first: 50) { totalCount nodes { fullDatabaseId url body state submittedAt " +
		"commit { oid } author { __typename login } " +
		"comments(first: 50) { totalCount nodes { fullDatabaseId path line body updatedAt } } " +
		"first: comments(first: 1) { nodes { fullDatabaseId " + ghReactions + " } } } } " +
		"reviewThreads(first: 100) { totalCount nodes { id isResolved " +
		"comments(first: 1) { nodes { pullRequestReview { fullDatabaseId } } } } }"

	ghCheckFields = " head: commits(last: 1) { nodes { commit { oid checkSuites(first: 50) { totalCount nodes " +
		"{ checkRuns(first: 50, filterBy: {checkType: LATEST}) { totalCount nodes " +
		"{ databaseId name status permalink title summary text startedAt completedAt } } } } } } }"
)

// ghCommits is a page of a request's commits, for the head a review saw.
type ghCommits struct {
	TotalCount int `json:"totalCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []struct {
		Commit struct {
			OID           string    `json:"oid"`
			CommittedDate time.Time `json:"committedDate"`
		} `json:"commit"`
	} `json:"nodes"`
}

// ghPull is one request of a batch, as GraphQL answers the fields above.
type ghPull struct {
	Number     int       `json:"number"`
	URL        string    `json:"url"`
	HeadRefOid string    `json:"headRefOid"`
	Commits    ghCommits `json:"commits"`
	Comments   *struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			ID        bigID         `json:"fullDatabaseId"`
			URL       string        `json:"url"`
			Body      string        `json:"body"`
			CreatedAt time.Time     `json:"createdAt"`
			UpdatedAt time.Time     `json:"updatedAt"`
			Author    actor         `json:"author"`
			Reactions reactionNodes `json:"reactions"`
		} `json:"nodes"`
	} `json:"comments"`
	Reviews *struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			ID          bigID     `json:"fullDatabaseId"`
			URL         string    `json:"url"`
			Body        string    `json:"body"`
			State       string    `json:"state"`
			SubmittedAt time.Time `json:"submittedAt"`
			Commit      struct {
				OID string `json:"oid"`
			} `json:"commit"`
			Author   actor `json:"author"`
			Comments struct {
				TotalCount int `json:"totalCount"`
				Nodes      []struct {
					ID        bigID     `json:"fullDatabaseId"`
					Path      string    `json:"path"`
					Line      int       `json:"line"`
					Body      string    `json:"body"`
					UpdatedAt time.Time `json:"updatedAt"`
				} `json:"nodes"`
			} `json:"comments"`
			First struct {
				Nodes []struct {
					ID        bigID         `json:"fullDatabaseId"`
					Reactions reactionNodes `json:"reactions"`
				} `json:"nodes"`
			} `json:"first"`
		} `json:"nodes"`
	} `json:"reviews"`
	ReviewThreads struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			ID         string `json:"id"`
			IsResolved bool   `json:"isResolved"`
			Comments   struct {
				Nodes []struct {
					PullRequestReview struct {
						ID bigID `json:"fullDatabaseId"`
					} `json:"pullRequestReview"`
				} `json:"nodes"`
			} `json:"comments"`
		} `json:"nodes"`
	} `json:"reviewThreads"`
	Head *struct {
		Nodes []struct {
			Commit struct {
				OID         string `json:"oid"`
				CheckSuites struct {
					TotalCount int `json:"totalCount"`
					Nodes      []struct {
						CheckRuns struct {
							TotalCount int `json:"totalCount"`
							Nodes      []struct {
								ID          bigID     `json:"databaseId"`
								Name        string    `json:"name"`
								Status      string    `json:"status"`
								Permalink   string    `json:"permalink"`
								Title       string    `json:"title"`
								Summary     string    `json:"summary"`
								Text        string    `json:"text"`
								StartedAt   time.Time `json:"startedAt"`
								CompletedAt time.Time `json:"completedAt"`
							} `json:"nodes"`
						} `json:"checkRuns"`
					} `json:"nodes"`
				} `json:"checkSuites"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"head"`
}

// loadPulls reads each request with what need names in one query, and the
// rest of a long request's commits in more. A request whose notes a page
// cut off is left out, for the caller to open alone.
func (h Host) loadPulls(ctx context.Context, numbers []int, need ReviewNeed) (map[int]*ReviewPR, error) {
	fields := ghPullFields

	switch {
	case need.Comments:
		fields += ghCommentFields
	case need.Inline:
		fields += ghInlineFields
	case need.Check:
		fields += ghCheckFields
	}

	var payload struct {
		Data struct {
			Viewer struct {
				Login string `json:"login"`
			} `json:"viewer"`
			Repository map[string]ghPull `json:"repository"`
		} `json:"data"`
	}

	if err := h.decode(ctx, &payload, pullsQuery(numbers, fields, "viewer { login } ")...); err != nil {
		return nil, err
	}

	out := map[int]*ReviewPR{}

	var (
		mu   sync.Mutex
		long []int
	)

	for _, n := range numbers {
		pull, ok := payload.Data.Repository[pullAlias(n)]
		if !ok || pull.Number == 0 {
			return nil, fmt.Errorf("gh answered nothing for request %d", n)
		}

		if pull.Commits.TotalCount > len(pull.Commits.Nodes) {
			long = append(long, n)
		} else if p := pull.reviewPR(h, payload.Data.Viewer.Login); p != nil {
			out[n] = p
		}
	}

	// a long branch is common enough to read its other commits here, where
	// opening the request alone costs four calls in a row
	eachParallel(long, func(n int) {
		pull := payload.Data.Repository[pullAlias(n)]
		if err := h.moreCommits(ctx, n, &pull.Commits); err != nil {
			return
		}

		if p := pull.reviewPR(h, payload.Data.Viewer.Login); p != nil {
			mu.Lock()
			defer mu.Unlock()

			out[n] = p
		}
	})

	return out, nil
}

// moreCommits reads the pages of request n's commits after the first into c.
func (h Host) moreCommits(ctx context.Context, n int, c *ghCommits) error {
	for cursor := c.PageInfo.EndCursor; len(c.Nodes) < c.TotalCount; {
		if cursor == "" {
			return fmt.Errorf("gh gave no cursor past the first commits of request %d", n)
		}

		var payload struct {
			Data struct {
				Repository map[string]struct {
					Commits ghCommits `json:"commits"`
				} `json:"repository"`
			} `json:"data"`
		}

		fields := fmt.Sprintf("commits(first: 100, after: %q) "+
			"{ pageInfo { hasNextPage endCursor } nodes { commit { oid committedDate } } }", cursor)

		if err := h.decode(ctx, &payload, pullsQuery([]int{n}, fields, "")...); err != nil {
			return err
		}

		page := payload.Data.Repository[pullAlias(n)].Commits
		if len(page.Nodes) == 0 {
			return fmt.Errorf("gh gave an empty page of the commits of request %d", n)
		}

		c.Nodes = append(c.Nodes, page.Nodes...)

		if cursor = page.PageInfo.EndCursor; !page.PageInfo.HasNextPage {
			break
		}
	}

	return nil
}

// reviewPR is the request as OpenReviews returns it, with its notes loaded.
// It is nil when a page cut one of its lists off.
func (g ghPull) reviewPR(h Host, viewer string) *ReviewPR {
	if g.Commits.TotalCount > len(g.Commits.Nodes) {
		return nil
	}

	p := &ReviewPR{
		h: h, Number: strconv.Itoa(g.Number), HeadSHA: g.HeadRefOid, URL: g.URL, viewer: viewer,
		loaded: &loadedReviews{reactions: map[string][]reaction{}},
	}

	for _, c := range g.Commits.Nodes {
		p.Commits = append(p.Commits, ReviewCommit{SHA: c.Commit.OID, At: c.Commit.CommittedDate})
	}

	sort.Slice(p.Commits, func(i, j int) bool { return p.Commits[i].At.Before(p.Commits[j].At) })

	if !g.loadComments(p) || !g.loadInline(p) || !g.loadChecks(p) {
		return nil
	}

	return p
}

func (g ghPull) loadComments(p *ReviewPR) bool {
	if g.Comments == nil {
		return true
	}

	if g.Comments.TotalCount > len(g.Comments.Nodes) {
		return false
	}

	l := p.loaded
	l.hasComments = true

	for _, c := range g.Comments.Nodes {
		if c.Reactions.cut() {
			return false
		}

		n := Note{
			ID:        string(c.ID),
			URL:       c.URL,
			Author:    c.Author.name(),
			Body:      c.Body,
			Stored:    c.Body,
			SHA:       p.ShaBefore(c.CreatedAt),
			CreatedAt: c.CreatedAt,
			UpdatedAt: cmp.Or(c.UpdatedAt, c.CreatedAt),
		}

		l.comments = append(l.comments, n)
		l.reactions[reactionKey(n)] = c.Reactions.list()
	}

	return true
}

func (g ghPull) loadInline(p *ReviewPR) bool {
	if g.Reviews == nil {
		return true
	}

	if g.Reviews.TotalCount > len(g.Reviews.Nodes) || g.ReviewThreads.TotalCount > len(g.ReviewThreads.Nodes) {
		return false
	}

	l := p.loaded
	l.hasInline = true

	for _, t := range g.ReviewThreads.Nodes {
		thread := reviewThread{id: t.ID, resolved: t.IsResolved}
		if len(t.Comments.Nodes) > 0 {
			thread.review = string(t.Comments.Nodes[0].PullRequestReview.ID)
		}

		l.threads = append(l.threads, thread)
	}

	for _, r := range g.Reviews.Nodes {
		if r.Comments.TotalCount > len(r.Comments.Nodes) {
			return false
		}

		review := Note{
			ID:        string(r.ID),
			URL:       r.URL,
			Author:    r.Author.name(),
			Body:      r.Body,
			Stored:    r.Body,
			SHA:       r.Commit.OID,
			CreatedAt: r.SubmittedAt,
			UpdatedAt: r.SubmittedAt,
			Inline:    true,
			Pending:   strings.EqualFold(r.State, "PENDING"),
		}

		comments := make([]reviewComment, 0, len(r.Comments.Nodes))

		for _, c := range r.Comments.Nodes {
			id, err := strconv.ParseInt(string(c.ID), 10, 64)
			if err != nil {
				return false
			}

			comments = append(comments, reviewComment{
				ID: id, Path: c.Path, Line: c.Line, Body: c.Body, UpdatedAt: c.UpdatedAt,
			})
		}

		if foldComments(&review, comments) {
			for _, t := range l.threads {
				if t.review == review.ID {
					review.Threads = append(review.Threads, t.id)
				}
			}
		}

		for _, first := range r.First.Nodes {
			if first.Reactions.cut() {
				return false
			}

			l.reactions[reactionKey(review)] = first.Reactions.list()
		}

		l.inline = append(l.inline, review)
	}

	return true
}

func (g ghPull) loadChecks(p *ReviewPR) bool {
	if g.Head == nil {
		return true
	}

	l := p.loaded
	l.hasChecks = true

	for _, head := range g.Head.Nodes {
		suites := head.Commit.CheckSuites
		if suites.TotalCount > len(suites.Nodes) {
			return false
		}

		for _, s := range suites.Nodes {
			if s.CheckRuns.TotalCount > len(s.CheckRuns.Nodes) {
				return false
			}

			for _, c := range s.CheckRuns.Nodes {
				l.checks = append(l.checks, Note{
					ID:        string(c.ID),
					URL:       c.Permalink,
					Author:    c.Name,
					Body:      strings.TrimSpace(strings.Join([]string{c.Title, c.Summary, c.Text}, "\n\n")),
					SHA:       head.Commit.OID,
					CreatedAt: c.StartedAt,
					UpdatedAt: cmp.Or(c.CompletedAt, c.StartedAt),
					Concluded: strings.EqualFold(c.Status, "COMPLETED"),
				})
			}
		}
	}

	return true
}

const (
	glAwards = "awardEmoji { nodes { name user { username } } }"

	glNoteFields = "id body system resolvable resolved createdAt updatedAt author { username } "

	glCommentFields = " notes(first: 100) { pageInfo { hasNextPage } nodes { " + glNoteFields + glAwards + " } }"

	glInlineFields = " discussions(first: 100) { pageInfo { hasNextPage } nodes { id notes(first: 1) { nodes { " +
		glNoteFields + "position { newPath newLine diffRefs { headSha } } " + glAwards + " } } } }"
)

// glNote is a note as GitLab's GraphQL answers it. Its times are whole
// seconds where REST gives milliseconds, so a review's times read up to a
// second early here.
type glNote struct {
	ID         string    `json:"id"`
	Body       string    `json:"body"`
	System     bool      `json:"system"`
	Resolvable bool      `json:"resolvable"`
	Resolved   bool      `json:"resolved"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Author     actor     `json:"author"`
	Position   *struct {
		NewPath  string `json:"newPath"`
		NewLine  int    `json:"newLine"`
		DiffRefs struct {
			HeadSHA string `json:"headSha"`
		} `json:"diffRefs"`
	} `json:"position"`
	AwardEmoji reactionNodes `json:"awardEmoji"`
}

type glPage struct {
	HasNextPage bool `json:"hasNextPage"`
}

type glMergeRequest struct {
	IID         string `json:"iid"`
	WebURL      string `json:"webUrl"`
	DiffHeadSha string `json:"diffHeadSha"`
	Commits     struct {
		PageInfo glPage `json:"pageInfo"`
		Nodes    []struct {
			SHA           string    `json:"sha"`
			CommittedDate time.Time `json:"committedDate"`
		} `json:"nodes"`
	} `json:"commits"`
	Notes *struct {
		PageInfo glPage   `json:"pageInfo"`
		Nodes    []glNote `json:"nodes"`
	} `json:"notes"`
	Discussions *struct {
		PageInfo glPage `json:"pageInfo"`
		Nodes    []struct {
			ID    string `json:"id"`
			Notes struct {
				Nodes []glNote `json:"nodes"`
			} `json:"notes"`
		} `json:"nodes"`
	} `json:"discussions"`
}

// loadMergeRequests is loadPulls on GitLab: one query for the merge requests
// numbers names, kept few enough for its complexity limit.
func (h Host) loadMergeRequests(ctx context.Context, numbers []int, need ReviewNeed) (map[int]*ReviewPR, error) {
	fields := "iid webUrl diffHeadSha commits(first: 100) { pageInfo { hasNextPage } nodes { sha committedDate } }"

	switch {
	case need.Comments:
		fields += glCommentFields
	case need.Inline:
		fields += glInlineFields
	}

	var nodes []glMergeRequest

	viewer, err := h.mergeRequestsQuery(ctx, numbers, fields, &nodes)
	if err != nil {
		return nil, err
	}

	out := map[int]*ReviewPR{}

	for _, mr := range nodes {
		n, err := strconv.Atoi(mr.IID)
		if err != nil {
			return nil, fmt.Errorf("glab graphql: merge request iid %q", mr.IID)
		}

		if p := mr.reviewPR(h, viewer); p != nil {
			out[n] = p
		}
	}

	return out, nil
}

// reviewPR is the merge request as OpenReviews returns it, with its notes
// loaded. It is nil when a page cut one of its lists off.
func (g glMergeRequest) reviewPR(h Host, viewer string) *ReviewPR {
	if g.Commits.PageInfo.HasNextPage {
		return nil
	}

	p := &ReviewPR{
		h: h, Number: g.IID, HeadSHA: g.DiffHeadSha, URL: g.WebURL, viewer: viewer,
		loaded: &loadedReviews{reactions: map[string][]reaction{}},
	}

	for _, c := range g.Commits.Nodes {
		p.Commits = append(p.Commits, ReviewCommit{SHA: c.SHA, At: c.CommittedDate})
	}

	sort.Slice(p.Commits, func(i, j int) bool { return p.Commits[i].At.Before(p.Commits[j].At) })

	l := p.loaded

	if g.Notes != nil {
		if g.Notes.PageInfo.HasNextPage {
			return nil
		}

		l.hasComments = true

		for _, c := range g.Notes.Nodes {
			if c.System {
				continue
			}

			id := tailID(c.ID)
			n := Note{
				ID:        id,
				URL:       p.URL + "#note_" + id,
				Author:    c.Author.name(),
				Body:      c.Body,
				Stored:    c.Body,
				SHA:       p.ShaBefore(c.CreatedAt),
				CreatedAt: c.CreatedAt,
				UpdatedAt: cmp.Or(c.UpdatedAt, c.CreatedAt),
			}

			l.comments = append(l.comments, n)
			l.reactions[reactionKey(n)] = c.AwardEmoji.list()
		}
	}

	if g.Discussions != nil {
		if g.Discussions.PageInfo.HasNextPage {
			return nil
		}

		l.hasInline = true

		for _, d := range g.Discussions.Nodes {
			disc := discussion{ID: tailID(d.ID)}

			for _, c := range d.Notes.Nodes {
				note, ok := c.discussionNote()
				if !ok {
					return nil
				}

				disc.Notes = append(disc.Notes, note)
				l.reactions["inline/"+strconv.FormatInt(note.ID, 10)] = c.AwardEmoji.list()
			}

			l.discussions = append(l.discussions, disc)
		}
	}

	return p
}

// discussionNote is the note as REST spells it. ok is false for an id that
// is no number, which REST could not be asked about.
func (n glNote) discussionNote() (discussionNote, bool) {
	id, err := strconv.ParseInt(tailID(n.ID), 10, 64)
	if err != nil {
		return discussionNote{}, false
	}

	out := discussionNote{
		ID: id, Body: n.Body, System: n.System, Resolvable: n.Resolvable, Resolved: n.Resolved,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
	}
	out.Author.Username = n.Author.name()

	if n.Position != nil {
		out.Position = &struct {
			NewPath string `json:"new_path"`
			NewLine int    `json:"new_line"`
			HeadSHA string `json:"head_sha"`
		}{NewPath: n.Position.NewPath, NewLine: n.Position.NewLine, HeadSHA: n.Position.DiffRefs.HeadSHA}
	}

	return out, true
}
