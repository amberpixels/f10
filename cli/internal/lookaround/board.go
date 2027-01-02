package lookaround

import (
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
)

// Version is the Board JSON's version; a change to a stage rule or a
// field's meaning bumps it with the spec.
const Version = 6

// The two views a board is.
const (
	ViewFeed  = "feed"
	ViewState = "state"
)

// A Board is one project's feed or rows, with where each fact came from.
type Board struct {
	Version     int       `json:"version"`
	GeneratedAt time.Time `json:"generated_at"`
	View        string    `json:"view"`
	Project     Project   `json:"project"`
	Window      Window    `json:"window"`
	Sources     []Source  `json:"sources"`
	Rows        []Row     `json:"rows"`           // the state view's; empty in the feed
	Feed        *Feed     `json:"feed,omitempty"` // the feed view's

	// People and Viewer are the facts' own, kept off the JSON: they say
	// which rows are the user's, which is the reader's fact and not the board's
	People []Person `json:"-"`
	Viewer string   `json:"-"`
	// Reader is what the rows and the people map settle about them
	Reader Reader `json:"-"`
}

// Project names the project the board is about.
type Project struct {
	ID       string `json:"id"`                 // the normalised remote, `github.com/org/repo`
	Name     string `json:"name"`               // the main checkout's basename
	Host     string `json:"host,omitempty"`     // gh or glab
	Checkout string `json:"checkout,omitempty"` // the main checkout; empty with no checkout read
	Remote   bool   `json:"remote"`             // local collectors skipped
	// LocalOnly is a checkout with no origin remote: no host to read, so
	// the board is this machine's alone.
	LocalOnly bool `json:"local_only,omitempty"`
}

// Ref is request n as the project's host writes it: #12, or !12 on GitLab.
func (p Project) Ref(n int) string { return forge.Host{Name: p.Host}.Ref(n) }

// requestKey reports a row keyed by its request, #12 or !12, because no
// task names it.
func requestKey(key string) bool { return strings.HasPrefix(key, "#") || strings.HasPrefix(key, "!") }

// Window is the period the board covers: the feed's span, or the time
// since which the state view's done rows count.
type Window struct {
	Since time.Time `json:"since"`
	// End closes the feed's span, exclusive; zero in the state view.
	End time.Time `json:"end,omitzero"`
	// Chosen is how the feed's span was picked: the window named
	// (`today`, `last-week`, a date) or the default's pick.
	Chosen string `json:"chosen,omitempty"`
	// Fallback is the default falling back to the last working day
	// because today has no activity yet.
	Fallback bool `json:"fallback,omitempty"`
}

// NoteLocalOnly is the host source's note on a checkout with no origin
// remote; board.html matches the same text.
const NoteLocalOnly = "local only"

// The three sources, in the order the board lists them.
const (
	SourceHost    = "host"
	SourceTracker = "tracker"
	SourceLocal   = "local"
)

// A Source is one collector's result: ok with its facts in, failed with
// its error, or skipped on purpose. A failed one contributes nothing, unless
// it is stale: then the board shows what it last read.
type Source struct {
	Name    string   `json:"name"`
	OK      bool     `json:"ok"`
	Skipped bool     `json:"skipped,omitempty"`
	Error   string   `json:"error,omitempty"`
	Notes   []string `json:"notes,omitempty"`
	TookMS  int64    `json:"took_ms"`
	// Stale marks a failed source whose rows come from an earlier read,
	// and ReadAt is when that read ran
	Stale  bool       `json:"stale,omitempty"`
	ReadAt *time.Time `json:"read_at,omitempty"`
}

// The stages, in the order the board lists rows.
const (
	StageAsksWaiting      = "asks-waiting"
	StageBlocked          = "blocked"
	StageReady            = "ready"
	StageInReview         = "in-review"
	StagePROpen           = "pr-open"
	StageImplementing     = "implementing"
	StagePlanning         = "planning"
	StagePlanned          = "planned"
	StageMergedUnfinished = "merged-unfinished"
	StageNext             = "next"
	StageDone             = "done"
)

// StageAbandoned is a feed row's request closed unmerged, drawn in its
// group's place; the board's page matches the same text.
const StageAbandoned = "abandoned"

// Stages is every stage in listing order.
var Stages = []string{
	StageAsksWaiting, StageBlocked, StageReady, StageInReview, StagePROpen,
	StageImplementing, StagePlanning, StagePlanned, StageMergedUnfinished, StageNext, StageDone,
}

// The groups the state's rows draw under, in listing order.
const (
	GroupInProgress = "in progress"
	GroupNext       = "next"
	GroupDone       = "done"
)

// StateGroups is every state group in listing order.
var StateGroups = []string{GroupInProgress, GroupNext, GroupDone}

// StateGroup is the heading a state row draws under: a row held only by
// its base, with no work of its own, is still next. board.html's group()
// mirrors it.
func StateGroup(r Row) string {
	switch {
	case r.Stage == StageNext:
		return GroupNext
	case r.Stage == StageDone:
		return GroupDone
	case r.Stage == StageBlocked && len(r.BlockedBy) > 0 &&
		r.Where.Worktree == "" && r.Where.Branch == "" && r.Where.PR == nil:
		return GroupNext
	default:
		return GroupInProgress
	}
}

// StateRank orders state rows: by group, then by stage, except that a row
// waiting on its base follows the rows that can start now.
func StateRank(r Row) int {
	stage := slices.Index(Stages, r.Stage)
	if StateGroup(r) == GroupNext {
		stage = len(Stages) - stage
	}

	return slices.Index(StateGroups, StateGroup(r))*(len(Stages)+1) + stage
}

// Where a stage's or a group's evidence came from: local state, the
// traces f10 left on the host, the host's certain facts (a merge, a
// creation), the tracker's list, or the host's facts read as a guess.
const (
	FromLocal   = "local"
	FromTrace   = "trace"
	FromHost    = "host"
	FromTracker = "tracker"
	FromGuessed = "guessed"
)

// A Row is one task, or one request naming no task.
type Row struct {
	Key          string       `json:"key"` // the task id, else `#<number>`
	Task         *Task        `json:"task,omitempty"`
	Stage        string       `json:"stage"`
	StageFrom    string       `json:"stage_from"`
	Who          Who          `json:"who"`
	Where        Where        `json:"where"`
	Review       *ReviewFacts `json:"review,omitempty"`
	BlockedBy    []string     `json:"blocked_by,omitempty"`
	LastActivity time.Time    `json:"last_activity,omitzero"`
	Next         Next         `json:"next"`
	// Progress is how far the task is and whose move it is, which every
	// page draws as its bar. A bundle's lead carries the bundle's: its
	// least advanced member's
	Progress *Progress `json:"progress,omitempty"`
	// In is the lead of the bundle the row ships with, "" for a lead and
	// for a task shipped alone
	In string `json:"in,omitempty"`
	// Bundle is set on a lead: every task its request delivers
	Bundle *Bundle `json:"bundle,omitempty"`
	// SignOff is the row's own, nil for a task nobody has to accept
	SignOff *SignOff `json:"sign_off,omitempty"`
	// Size is how big the row's work is: its task's, and very large for a
	// bundle, whatever its members are
	Size string `json:"size,omitempty"`
	// AgentHere says an agent is open in the row's worktree, so a command
	// has somebody to go to. Nil is a host that was not read
	AgentHere *bool `json:"agent_here,omitempty"`

	// Own marks the reader's row and Theirs one known to be somebody else's.
	// Neither is set where the board cannot tell. Off the JSON, as Viewer is
	Own    bool `json:"-"`
	Theirs bool `json:"-"`
}

// A Bundle is the tasks one request delivers, the lead first, each once.
type Bundle struct {
	Members []Member `json:"members"`
}

// A Member is one task of a bundle, with its own bar and sign-off.
type Member struct {
	Key  string `json:"key"`
	Task *Task  `json:"task,omitempty"`
	// PR is the member's own request, merged into the bundle's branch,
	// nil for a member built in that branch
	PR *PRRef `json:"pr,omitempty"`
	// Progress is nil for a member the board holds nothing else about
	Progress *Progress `json:"progress,omitempty"`
	SignOff  *SignOff  `json:"sign_off,omitempty"`
}

// A SignOff is one person's acceptance of a task's work. Viewer says the
// person asked is the board's reader.
type SignOff struct {
	Who    string    `json:"who"`
	Given  bool      `json:"given,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at,omitzero"`
	Viewer bool      `json:"viewer,omitempty"`
}

// The steps of a task's road, in order. A task is in one of them, and
// every step before it counts as passed, skipped or not.
const (
	StepIdea     = "idea"
	StepPlanned  = "planned"
	StepBuilt    = "built"
	StepReviewed = "reviewed"
	StepReady    = "ready"
	StepDone     = "done"
)

// Steps is every step in order.
var Steps = []string{StepIdea, StepPlanned, StepBuilt, StepReviewed, StepReady, StepDone}

// Whose move a task waits on: its person's, an agent's, or someone else's.
const (
	MoverPerson  = "person"
	MoverAgent   = "agent"
	MoverDrive   = "daemon" // the daemon, at a step of its own
	MoverBlocked = "blocked"
)

// Progress is where a task stands on its road. It reads the current part
// alone: a task whose earlier requests merged is as far as its newest one.
type Progress struct {
	Step string `json:"step"`
	// Guessed marks a Reviewed step this clone could not compare with the
	// request's head, so commits after the review may be unseen
	Guessed bool `json:"guessed,omitempty"`
	// Round is the review round, from the second on
	Round int `json:"round,omitempty"`
	// Mover is empty for a task with nothing owed. Who names a person's
	// move, and Viewer says that person is the board's reader, whoever's
	// row it is
	Mover  string `json:"mover,omitempty"`
	Who    string `json:"who,omitempty"`
	Viewer bool   `json:"viewer,omitempty"`
	Move   string `json:"move,omitempty"`
	// Part is the current part's number where the task has earlier ones,
	// and Parts are those, oldest first
	Part  int    `json:"part,omitempty"`
	Parts []Part `json:"parts,omitempty"`
	// Left is what a declared part leaves of the task, where it said
	Left string `json:"left,omitempty"`
	// Declared says the open request is declared a part of its task
	Declared bool `json:"declared,omitempty"`
	// Holds are the facts that keep the current part from merging, each a
	// Hold word, the one its move names first
	Holds []string `json:"holds,omitempty"`
	// Since is when the step the move names began, set only for one a running
	// batch has on record. From SlowAt it takes longer than such steps do, and
	// Look is what to look at then
	Since  time.Time `json:"since,omitzero"`
	SlowAt time.Time `json:"slow_at,omitzero"`
	Look   string    `json:"look,omitempty"`
	// AgentWait is set while the task's agent waits for a person in its pane
	AgentWait *AgentWait `json:"agent_wait,omitempty"`
	// About is Move as facts, nil with no move. A client reads these, never
	// the sentence
	About *About `json:"about,omitempty"`
}

// say writes the move from its parts, so the sentence and the facts a client
// reads never part.
func (p *Progress) say(a About) {
	p.Move, p.About = a.line(), nil
	if p.Move != "" {
		p.About = &a
	}
}

// An About is what a move is about. What and Why are its two parts: the move
// itself and the reason, "" for none.
type About struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
	// Kind is a Kind word for a move a client treats in its own way
	Kind string `json:"kind,omitempty"`
	// Hold is the Hold word of what the move settles or waits for
	Hold string `json:"hold,omitempty"`
	// ShipsWith is the lead, while shipping with it is the move
	ShipsWith string `json:"ships_with,omitempty"`
}

func (a About) line() string {
	if a.Why == "" {
		return a.What
	}

	return a.What + ": " + a.Why
}

// The kinds of move a client tells from the others.
const (
	// KindAnswer is the agent's question, held by the inbox
	KindAnswer = "answer"
	// KindReview is the open request to review, and KindReviewAgain the same
	// after commits that came since the last review
	KindReview      = "review"
	KindReviewAgain = "review-again"
)

// An AgentWait is what an agent waits for in its pane, and the workspace
// that is in. Kind is permission or question, "" where only the host knows.
type AgentWait struct {
	Kind      string `json:"kind,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

// What can hold a part back. An agent settles the first group, the checks
// pass by themselves, and the last group waits for another person or a date.
const (
	HoldFindings         = "findings"
	HoldChangesRequested = "changes-requested"
	HoldConflict         = "conflict"
	HoldBehind           = "behind"
	HoldChecksRed        = "checks-red"
	HoldDescription      = "description"

	HoldChecksRunning = "checks-running"

	HoldReview     = "review"
	HoldBase       = "base"
	HoldMember     = "member"
	HoldSignOff    = "sign-off"
	HoldMergeRules = "merge-rules"
	HoldVerdict    = "verdict"
)

// Holds is every hold word, in the order a move names them.
var Holds = []string{
	HoldBase, HoldVerdict, HoldFindings, HoldChangesRequested, HoldReview, HoldConflict, HoldBehind,
	HoldChecksRed, HoldChecksRunning, HoldMember, HoldSignOff, HoldMergeRules, HoldDescription,
}

// WaitingOn reports a hold that waits for another person or a date.
func WaitingOn(hold string) bool {
	switch hold {
	case HoldReview, HoldBase, HoldMember, HoldSignOff, HoldMergeRules, HoldVerdict:
		return true
	}

	return false
}

// SettleableHold reports a hold an agent settles.
func SettleableHold(hold string) bool {
	switch hold {
	case HoldFindings, HoldChangesRequested, HoldConflict, HoldBehind, HoldChecksRed, HoldDescription:
		return true
	}

	return false
}

// Waiting reports a part that waits for another person or a date.
func Waiting(holds []string) bool { return slices.ContainsFunc(holds, WaitingOn) }

// Settleable reports a part an agent can move on: something it settles
// holds it.
func Settleable(holds []string) bool { return slices.ContainsFunc(holds, SettleableHold) }

// A Part is one merged request of a task with a later part.
type Part struct {
	Number   int       `json:"number"`
	URL      string    `json:"url,omitempty"`
	MergedAt time.Time `json:"merged_at,omitzero"`
}

// A Task is a tracker row.
type Task struct {
	ID       string `json:"id"`
	Title    string `json:"title,omitempty"`
	URL      string `json:"url,omitempty"`
	APIURL   string `json:"api_url,omitempty"` // the address the tracker's API takes, where the driver gives one
	Status   string `json:"status,omitempty"`
	Priority string `json:"priority,omitempty"`
	Size     string `json:"size,omitempty"` // how big it is, one of trackerdriver.Sizes
	Assignee string `json:"assignee,omitempty"`
	After    string `json:"after,omitempty"` // the base its body names
	// Created is when the tracker created it, where the tracker says.
	Created time.Time `json:"created,omitzero"`
}

// Who is working on the row, and who it waits on.
type Who struct {
	Agent       string   `json:"agent,omitempty"`        // the Herdr agent in its worktree
	AgentStatus string   `json:"agent_status,omitempty"` // idle, working, done, blocked
	Model       string   `json:"model,omitempty"`
	Author      string   `json:"author,omitempty"` // the request's author
	Assignees   []string `json:"assignees,omitempty"`
	Reviewers   []string `json:"reviewers,omitempty"`  // requested and not yet heard from
	Committers  []string `json:"committers,omitempty"` // the author emails on the row's commits
	// Person is the one name the row groups under: the assignee, else the
	// author, else the first committer, through the people map where it matches.
	Person string `json:"person,omitempty"`
}

// Where the work is.
type Where struct {
	PR        *PRRef `json:"pr,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Worktree  string `json:"worktree,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	// BranchLeft marks a merged row whose branch outlived its worktree
	BranchLeft bool `json:"branch_left,omitempty"`
}

// A PRRef is the request a row hangs on.
type PRRef struct {
	Number    int    `json:"number"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	State     string `json:"state"` // open, merged or closed
	Draft     bool   `json:"draft,omitempty"`
	Head      string `json:"head,omitempty"`
	Base      string `json:"base,omitempty"`
	Mergeable string `json:"mergeable,omitempty"` // clean, conflicts, blocked or behind
	Checks    string `json:"checks,omitempty"`    // green, red or pending
	// Text says the description is behind the head, such as "2 commits
	// behind". It is "head moved" where this clone cannot count, and "" when
	// the description covers the head
	Text string `json:"text,omitempty"`
	// HeldBy is what a merged request still waits in, a task's id or else a
	// branch, until that one's own request lands. LandedOn is the branch it
	// was delivered to. Both are "" where nobody knows
	HeldBy   string `json:"held_by,omitempty"`
	LandedOn string `json:"landed_on,omitempty"`
}

// ReviewFacts is what the row's reviews add up to.
type ReviewFacts struct {
	Step             string `json:"step,omitempty"` // the step the state block names
	Round            int    `json:"round,omitempty"`
	Open             int    `json:"open,omitempty"`
	Asks             int    `json:"asks,omitempty"`
	Approvals        int    `json:"approvals,omitempty"`
	ChangesRequested int    `json:"changes_requested,omitempty"`
	RemoteOpen       bool   `json:"remote_open,omitempty"` // the declared remote reviewer left one unhandled
}

// Next is the row's next action: a command where one exists, else a
// sentence.
type Next struct {
	Command string `json:"command,omitempty"`
	Text    string `json:"text,omitempty"`
}

// The feed's groups, in the order it lists them.
const (
	GroupStarted  = "started"
	GroupUpdated  = "updated"
	GroupReviewed = "reviewed"
	GroupFinished = "finished"
	GroupNewTasks = "new-tasks"
)

// Groups is every feed group in listing order.
var Groups = []string{GroupStarted, GroupUpdated, GroupReviewed, GroupFinished, GroupNewTasks}

// A Feed is what changed in the window: one row per task whose requests
// were touched there, per touched request naming no task, and per task
// created there, and the open requests nobody touched, counted.
type Feed struct {
	Rows  []FeedRow `json:"rows"`
	Quiet Quiet     `json:"quiet"`
}

// Quiet is the open requests with no row in the window: no commits,
// reviews or status changes there.
type Quiet struct {
	Count  int       `json:"count"`
	Oldest time.Time `json:"oldest,omitzero"` // the oldest one's creation time
}

// A FeedRow is one task whose requests were touched in the window, one
// request naming no task, or one task created there.
type FeedRow struct {
	Group string `json:"group"`
	Key   string `json:"key"` // the task id, else `#<number>`, else the branch
	Task  *Task  `json:"task,omitempty"`
	PR    *PRRef `json:"pr,omitempty"`
	From  string `json:"from"`
	Who   Who    `json:"who"`
	// Owes is who the next move waits on: the author after a review, a
	// requested reviewer before one.
	Owes      string      `json:"owes,omitempty"`
	Abandoned bool        `json:"abandoned,omitempty"` // closed without merging, nothing later
	Related   []RelatedPR `json:"related,omitempty"`   // the task's requests opened before PR
	Summary   string      `json:"summary,omitempty"`   // what happened, one sentence
	At        time.Time   `json:"at"`                  // the latest event in the window
}

// How a task's earlier request relates to the one its feed row leads with.
const (
	RelationPart     = "part"      // the two overlapped
	RelationFollowUp = "follow-up" // it merged before the later one opened
	RelationReplaced = "replaced"  // it closed unmerged
)

// A RelatedPR is one of a task's earlier requests, beside the row's own.
type RelatedPR struct {
	Number   int    `json:"number"`
	URL      string `json:"url,omitempty"`
	State    string `json:"state"` // open, merged or closed
	Relation string `json:"relation"`
}
