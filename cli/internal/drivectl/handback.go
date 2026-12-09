package drivectl

import (
	"cmp"

	"github.com/amberpixels/f10/cli/internal/drivestore"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A HandBackKind is what a bare resume in a task's worktree does with it.
type HandBackKind int

const (
	// HandBackNew starts the task in a new batch of its own.
	HandBackNew HandBackKind = iota
	// HandBackDriven leaves it alone: a running batch runs it now.
	HandBackDriven
	// HandBackAsking leaves it alone: its batch waits on an answer to its ask.
	HandBackAsking
	// HandBackResume resumes the stopped batch that holds it.
	HandBackResume
)

// A HandBack is the decision, with the batch it names.
type HandBack struct {
	Kind   HandBackKind
	Number int
}

// HandBackOf decides a hand-back from the batch records, read here and never
// through the daemon. A stopped batch resumes only when it runs the target
// flow and no flow was typed, because a resume keeps the batch's own flow.
// A halted row's lease is free, so a new batch takes the task.
func HandBackOf(root string, names []string, target string, typed bool) HandBack {
	l, ok := drivestore.Live{}, false
	for _, id := range names {
		if l, ok = drivestore.Holding(root, id); ok {
			break
		}
	}

	if !ok {
		return HandBack{}
	}

	if !l.Running {
		a, err := ParseDriveArgs(l.Args)
		if err == nil && !typed && cmp.Or(a.Flow, "default") == target {
			return HandBack{Kind: HandBackResume, Number: l.Number}
		}

		return HandBack{}
	}

	for _, id := range names {
		i := drivestore.HolderOf(l.Tasks, id)
		if i < 0 {
			continue
		}

		switch out := l.Tasks[i].Outcome; {
		case out == nil:
			return HandBack{Kind: HandBackDriven, Number: l.Number}
		case out.Code == ui.ExitAsk:
			return HandBack{Kind: HandBackAsking, Number: l.Number}
		}

		break
	}

	return HandBack{}
}
