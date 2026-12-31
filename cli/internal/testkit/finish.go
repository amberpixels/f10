package testkit

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/state"
)

const (
	// GhView is the full read of GH-1's request, by its number, once GhHead picked it
	GhView  = "gh pr view 9 --json number,title,state,url,body,author,baseRefName,headRefName,headRefOid,isCrossRepository,mergeStateStatus,mergeCommit,createdAt,mergedAt,mergedBy,closedAt"
	GhRepo  = "gh repo view --json squashMergeAllowed,mergeCommitAllowed,rebaseMergeAllowed"
	GhMerge = "gh pr merge GH-1 --squash"
	GhDel   = "gh api -X DELETE repos/{owner}/{repo}/git/refs/heads/GH-1"
	GhStack = "gh pr list --base GH-1 --state open --limit 1000 --json number,url,headRefName"
	// GhOpenAll is every open request, which a parent's own is looked for in
	GhOpenAll = "gh pr list --state open --limit 1000 --json number,title,state,url,headRefName,body"
	LsRem     = "git ls-remote --heads origin GH-1"
	// DropRemoteRef is finish dropping the local copy of origin's branch along with the branch
	DropRemoteRef = "git update-ref -d refs/remotes/origin/GH-1"
	CurBr         = "git branch --show-current"
	WsList        = "herdr workspace list"

	// GhMergedInto and GlabMergedInto are the reads of the requests merged
	// into a branch other than the default one, whatever that one is named
	GhMergedInto   = "gh pr list --state merged --search -base:"
	GlabMergedInto = "glab api projects/:fullpath/merge_requests?not%5Btarget_branch%5D="
	// GhChecks is the head checks read, every PR number
	GhChecks = "gh api graphql --paginate -f query=" + forge.HeadChecksQuery + " -F owner={owner} -F name={repo} -F number="
	NoChecks = `{"data":{"repository":{"pullRequest":{"prev":{"nodes":[]},"head":{"nodes":[]}}}}}`

	// PrHead is GH-1's one request as the head listing names it
	PrHead   = `[{"number":9,"state":"OPEN","url":"https://gh/pr/9","headRefName":"GH-1"}]`
	PrOpen   = `{"state":"OPEN","url":"https://gh/pr/9","number":9,"baseRefName":"main","mergeCommit":null}`
	PrMerged = `{"state":"MERGED","url":"https://gh/pr/9","number":9,"baseRefName":"main","mergeCommit":{"oid":"m3rge"}}`
	AllowAll = `{"squashMergeAllowed":true,"mergeCommitAllowed":true,"rebaseMergeAllowed":true}`
)

func IndexAfter(calls []string, want string, after int) int {
	for i := after + 1; i < len(calls); i++ {
		if calls[i] == want {
			return i
		}
	}

	return -1
}

// SessionTask records id as this session's task, as a plan run's badge does.
func SessionTask(t *testing.T, id string) {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("F10_STATE_DIR", dir)
	t.Setenv("F10_SESSION_ID", "sess-1")

	if err := (&state.Run{Session: "sess-1", Task: id}).Save(t.Context(), dir, time.Now()); err != nil {
		t.Fatal(err)
	}
}
