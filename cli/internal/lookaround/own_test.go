package lookaround

import "testing"

// A row is the user's own when the person it groups under is the one the
// user's login and email resolve to, through the same people map.
func TestOwn(t *testing.T) {
	t.Parallel()

	people := []Person{
		{Name: "Ana", Tracker: "Ana Lima", Host: "ana-l", Emails: []string{"ana@example.com", "ana@work.example"}},
		{Name: "Ben", Host: "benk", Emails: []string{"ben@example.com"}},
	}

	for _, c := range []struct {
		name          string
		people        []Person
		person        string
		email, login  string
		assignee      string
		author        string
		committers    []string
		want          bool
		personIsGiven bool
	}{
		{name: "assigned to the login, no map", assignee: "ana-l", login: "ana-l", want: true},
		{name: "the login's case differs", assignee: "Ana-L", login: "ana-l", want: true},
		{name: "authored by the login, no map", author: "ana-l", login: "ana-l", want: true},
		{name: "committed by the email, no map", committers: []string{"ana@example.com"}, email: "ana@example.com", want: true},
		{
			name:       "committed by the email, and a login is known",
			committers: []string{"ana@example.com"}, email: "ana@example.com", login: "ana-l", want: true,
		},
		{name: "assigned to the login with no login saved", assignee: "ana-l", email: "ana@example.com"},
		{
			name: "the map joins a tracker name and an email", people: people,
			assignee: "Ana Lima", email: "ana@work.example", want: true,
		},
		{
			name: "the map joins two logins' worth of identities", people: people,
			author: "ana-l", email: "ana@example.com", login: "ana-l", want: true,
		},
		{
			// the board groups it under Ben, so it is not Ana's, though she committed
			name: "assigned to another, committed by the user", people: people,
			assignee: "benk", committers: []string{"ana@example.com"}, email: "ana@example.com", login: "ana-l",
		},
		{name: "another person's row", people: people, assignee: "benk", email: "ana@example.com", login: "ana-l"},
		{name: "a row under nobody", email: "ana@example.com", login: "ana-l"},
		{name: "no identity", assignee: "ana-l"},
	} {
		person := personOf(c.people, c.assignee, c.author, c.committers)
		if got := Own(c.people, person, c.email, c.login); got != c.want {
			t.Errorf("%s: Own(person %q) = %v, want %v", c.name, person, got, c.want)
		}
	}
}
