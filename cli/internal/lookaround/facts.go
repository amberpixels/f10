package lookaround

import (
	"context"
	"time"

	"github.com/amberpixels/f10/cli/internal/agentwait"
	"github.com/amberpixels/f10/cli/internal/branchmeta"
	"github.com/amberpixels/f10/cli/internal/bundle"
	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/prtext"
	"github.com/amberpixels/f10/cli/internal/state"
	"github.com/amberpixels/f10/cli/internal/trace"
)

// Facts is what the collectors found, before any interpretation.
type Facts struct {
	Project Project
	Prefix  string // the task id prefix, for reading ids off branches and titles
	Tasks   []Task
	PRs     []PR
	// Default is the default branch's name, "" where nothing said. A
	// request merged into any other branch may be absorbed, not landed
	Default string
	Local   *Local // nil when the local collector was skipped or failed
	// Pool is the tracker's open tasks beyond the list: the backlog the
	// candidates are drawn from. No row is derived from it. PoolRead says
	// this read answered it, so a failed one keeps what was saved
	Pool     []PoolTask `json:",omitempty"`
	PoolRead bool       `json:",omitempty"`
	People   []Person
	Sources  []Source
	// Viewer is the host login the CLI is signed in as, which tells which
	// rows are the user's own. It is "" where the host was not asked or did
	// not say
	Viewer string
	// Email is the reader's git email, given where the people map needs it to
	// find their entry. It is the caller's, so it is never saved
	Email string `json:"-"`
	// Assignees says what the tracker names an assignee by, AssigneeLogins or
	// AssigneeNames. It is "" on facts saved before it was kept
	Assignees string `json:",omitempty"`
	// KnownAs is the tracker name an earlier read learned for Viewer. A
	// finished task leaves the list and its assignee with it, so the evidence
	// goes when the reader's last open request merges
	KnownAs string `json:",omitempty"`

	// the feed's: what the host did in the window, each started task's
	// other requests by id, and a local-only checkout's branch tips
	Activity *forge.Activity
	Earlier  map[string][]forge.PR
	Tips     []Tip
	// Bases are the requests of the branches the window's merged ones went
	// into, where the window does not hold them. BasesUnread are the
	// branches a read failed for
	Bases       []forge.PR      `json:",omitempty"`
	BasesUnread map[string]bool `json:",omitempty"`

	// Edition names the skills and the CLI in each row's next command: the
	// caller's, which a board built in the daemon cannot take from its own
	Edition edition.Edition `json:"-"`
}

// What a tracker names an assignee by: the host's issues by login, a
// tracker of its own by a name.
const (
	AssigneeLogins = "logins"
	AssigneeNames  = "names"
)

// A PoolTask is a tracker task of the pool, with the links a candidate's
// reason reads: the task it is a subtask of, and the tasks its body names.
type PoolTask struct {
	Task

	Parent   string   `json:"parent,omitempty"`
	Mentions []string `json:"mentions,omitempty"`
	// Category is the category of a GitHub issue status, empty elsewhere
	Category string `json:"category,omitempty"`
}

// A Person joins the identities one person has across the sources: the
// tracker's name for them, their host login, the emails their commits
// carry. Every field but Name is optional.
type Person struct {
	Name    string
	Tracker string
	Host    string
	Emails  []string
}

// A PR is a request with what the host says around it.
type PR struct {
	forge.PR

	Block      *trace.State   `json:"block,omitempty"`
	Trailers   []trace.Parsed `json:"trailers,omitempty"`
	HeadExists *bool          `json:"head_exists,omitempty"` // read for merged requests only
	RemoteOpen bool           `json:"remote_open,omitempty"` // the declared remote reviewer left one unhandled
	// Text says an open request's description is behind its head, in
	// prtext's words, such as "2 commits behind". It is "" for one that covers it
	Text string `json:"text,omitempty"`
	// Behind counts the commits past the description. It is 0 where the
	// clone could not count them, since only a count holds a merge
	Behind int `json:"behind,omitempty"`
	// Absorbed marks a request merged into a branch that has not landed:
	// its work ships with that branch's request (bundle.Bases)
	Absorbed bool `json:"absorbed,omitempty"`
	// Nested marks one merged into another task's branch, landed or not:
	// the request that lands that branch is the part, never this one
	Nested bool `json:"nested,omitempty"`
	// Standing is where a merged one's work is, read as the board is drawn
	Standing bundle.Standing `json:"-"`
}

// NewPR is a request with its state block parsed from its body, so the
// board and status read one shape.
func NewPR(p forge.PR) PR {
	pr := PR{PR: p}
	if s, ok := trace.ParseState(p.Body); ok {
		pr.Block = &s
	}

	return pr
}

// ReadText fills Text from this clone alone: no fetch, so a head the clone
// lacks reads as moved. A failed read says the same, never nothing.
func (p *PR) ReadText(ctx context.Context, dir string) {
	if p.Status != forge.Open || p.Block == nil || p.Block.Head == "" || dir == "" {
		return
	}

	d, err := prtext.Of(ctx, dir, p.PR, nil)
	if err != nil {
		d.Moved = true
	}

	p.Text, p.Behind = d.Line(), len(d.Newer)
}

// Local is what this machine knows: live runs, worktrees, branches,
// plans, findings, verdicts, what the ledger closed, and Herdr's view.
type Local struct {
	Runs      []state.Run
	Worktrees []Worktree
	Branches  map[string]Branch    // by branch name
	Plans     map[string]time.Time // task id to the plan file's mtime
	Archived  map[string]bool      // task ids whose plan is archived
	Findings  map[string]Findings  // task id to its latest round
	Verdicts  map[string]string    // task id to its latest verdict
	Finished  map[string]bool      // task ids the ledger holds task_finished for
	// FinishedAt is when the ledger last recorded each one's finish
	FinishedAt map[string]time.Time
	// Series is each task's archived review series that ended a request,
	// oldest first: the parts merged before the board's window
	Series map[string][]SeriesPart
	// Delivered is the parents a batch or the watcher left open once their last subtask
	// finished (parent_delivered)
	Delivered map[string]bool
	// SignOffs is who has to accept each task and whether they did, by
	// bundle.Key
	SignOffs   map[string]bundle.SignOff
	Workspaces map[string]Workspace // worktree path to the Herdr workspace on it
	// HostRead says the agent host listed its agents for this read, so a
	// worktree with none has none
	HostRead bool `json:",omitempty"`
	// Dialogs are the dialogs the hooks hold open, by session, read only
	// where the host gave no agents
	Dialogs map[string]agentwait.Wait `json:",omitempty"`
	// Doing is what goes on with each task of the running batches
	Doing []drivestore.DoingOn `json:",omitempty"`
	// Asks is what the inbox holds of each task's question, by the task's id
	// in upper case. It alone says whether a task asks: a run keeps its
	// question until its turn reports, after the answer
	Asks map[string]Asked `json:",omitempty"`
	// Root is the storage root these were read from
	Root string `json:",omitempty"`
}

// Asked is a task's question as the inbox holds it: open, or answered last.
type Asked struct {
	Open bool
	At   time.Time // when it was asked
	Text string
	// Finish marks finish's own question, which no run holds
	Finish bool
	// Waiting is an answer its agent has not got yet, and Stopped says that
	// the batch that would send it does not run
	Waiting bool
	Stopped bool
}

// over reports a counting before b for a row that has both.
func (a Asked) over(b Asked) bool {
	if a.Open != b.Open {
		return a.Open
	}

	return a.At.After(b.At)
}

// A Tip is a local branch's last commit, what a checkout with no host
// shows in its feed.
type Tip struct {
	Branch string
	At     time.Time
}

// A Worktree is one checkout of the repo.
type Worktree struct {
	Path   string
	Branch string
	Ahead  int      // commits past its base
	Emails []string // the distinct author emails on those commits
	// Tip is when the newest of those commits was made, zero with none
	Tip time.Time
}

// A Branch is what the local config records on a branch.
type Branch struct {
	Task   string   // the id the branch is linked to, else what its name spells
	Riders []string // a bundle's other members
	After  string   // the base task recorded on it
	Model  string   // the agent's model, where start recorded it
	Agent  string   // the agent's profile as typed (opus:high), where start recorded one
	// Finish is a drive's record of running the branch's finish, while
	// that drive holds the task's lease
	Finish *branchmeta.DriveFinish
}

// Findings is a task's latest review round as its findings file holds it.
type Findings struct {
	Round int
	Open  int // findings with no verdict, or a verdict of ask
	At    time.Time
	// Reviewed is the commit the round reviewed. Compared says this clone
	// counted the commits after it. Behind is how many of them are new work,
	// which leaves out a merge of the base and a review step's or a
	// catchup's commit
	Reviewed string
	Compared bool
	Behind   int
	// Dirty says the round read uncommitted work, and Snapshot is the commit
	// that keeps that tree, "" where the round kept none
	Dirty    bool
	Snapshot string
}

// A SeriesPart is one archived review series' end: the request it closed,
// when, and the part declaration finish kept there.
type SeriesPart struct {
	PR   int
	At   time.Time
	Part bool
	Left string
}

// A Workspace is a Herdr workspace open on a worktree.
type Workspace struct {
	ID          string
	Label       string
	AgentStatus string
	Agents      []PaneAgent `json:",omitempty"`
}

// A PaneAgent is an agent in a workspace, with what it waits for in its
// pane, nil for nothing.
type PaneAgent struct {
	Name      string
	Status    string
	Session   string          `json:",omitempty"` // the agent program's own, as Run.Session names it
	Workspace string          // the one its pane is in, by its label
	Wait      *agentwait.Wait `json:",omitempty"`
}
