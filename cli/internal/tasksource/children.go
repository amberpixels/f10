package tasksource

import "errors"

var ErrNoParentLink = errors.New("the tracker has no parent link")

type RawChild struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	URL    string   `json:"url"`
	APIURL string   `json:"api_url"`
	State  string   `json:"state"`
	Labels []string `json:"labels"`
	// Type is the GitHub issue type's name, which only the host's issues set.
	Type  string `json:"-"`
	After string `json:"after"`
	Body  string `json:"body"`
	// Stated: State is the tracker's own, as Info reports it. Only the host's
	// issues set it. A driver's rows never claim it, whatever their state.
	Stated bool `json:"-"`
	// Kind is the kind the task itself states, as Info reports it.
	Kind string `json:"-"`
	// Dropped: closed with nothing delivered, which only GitHub's issues say
	Dropped bool `json:"-"`
}
