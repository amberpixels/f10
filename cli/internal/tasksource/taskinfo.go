package tasksource

// A TaskInfo is what the tracker says about a task beyond its branch.
type TaskInfo struct {
	Body   string
	Closed bool
	Stated bool     // Closed comes from the tracker: a driver reports no state
	Pull   bool     // the number is a pull request: GitHub numbers issues and PRs alike
	Labels []string // the host's labels; a driver reports none
	Type   string   // the GitHub issue type's name, which no other tracker reports

	// Kind is the kind the task itself states, "" where only labels name one.
	// Only a local task file states it, and it then wins over the labels.
	Kind string

	// Size is the size the tracker holds, "" for none.
	Size string
}
