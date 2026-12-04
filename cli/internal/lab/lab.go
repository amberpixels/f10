// Package lab reads agent runs (a before tree, an after tree, a transcript
// and the inputs the agent was given) and serves them as JSON to the lab UI.
// An eval run folder is one source of runs, and docs/evals.md gives its format.
package lab

import (
	"context"
	"encoding/json"
)

// A Source lists runs and opens them. An eval folder is one source. A task
// or a PR read from git will be another, so nothing here assumes a folder.
type Source interface {
	Runs(ctx context.Context) ([]RunInfo, error)
	// Open returns fs.ErrNotExist for an id Runs does not list.
	Open(ctx context.Context, id string) (Run, error)
}

// RunInfo names a run. Summary is whatever the source keeps about the run
// as a whole, such as an eval report, passed to the UI as is.
type RunInfo struct {
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Summary json.RawMessage `json:"summary,omitempty"`
	// Note is what the source could not read, such as why a run has no
	// transcript, for the UI to say beside the run.
	Note string `json:"note,omitempty"`
}

// A Run is one agent run: what the agent was handed, what it left, and how
// it got there.
type Run interface {
	Info() RunInfo
	// Files is every path in either tree, sorted, with its status.
	Files(ctx context.Context) ([]File, error)
	// Content is a file as one side holds it, fs.ErrNotExist when that side
	// has no such file.
	Content(ctx context.Context, side Side, path string) ([]byte, error)
	Transcript(ctx context.Context) ([]Event, error)
	Inputs(ctx context.Context) ([]Input, error)
	// Diff is the patch as the source wrote it, empty when it has none.
	Diff(ctx context.Context) ([]byte, error)
}

// A Side is one of a run's two trees.
type Side string

const (
	Before Side = "before"
	After  Side = "after"
)

// A Status is how a path changed from before to after.
type Status string

const (
	Added     Status = "added"
	Modified  Status = "modified"
	Deleted   Status = "deleted"
	Unchanged Status = "unchanged"
)

// A File is one path of a run, slash-separated. Link is true when either
// side holds a symlink there, which the content is the target of.
type File struct {
	Path   string `json:"path"`
	Status Status `json:"status"`
	Link   bool   `json:"link,omitempty"`
}

// An Event is one transcript event and its arrival in milliseconds since
// the run's first turn.
type Event struct {
	AtMS  int64           `json:"at_ms"`
	Event json.RawMessage `json:"event"`
}

// An Input is one thing the agent was given, such as its task.
type Input struct {
	Name string `json:"name"`
	Text string `json:"text"`
}
