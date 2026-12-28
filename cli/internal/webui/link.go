package webui

import "net/url"

// The app's routes a command links to.
const (
	ProjectPath = "/project"
	DayPath     = "/day"
	PickPath    = "/pick"
	// MePath is every project's Day on one page.
	MePath = "/me"
)

// Link is the address of one of the app's pages on addr, with the sign-in
// code in its fragment: a fragment reaches no server and no Referer.
func Link(addr, path string, q url.Values, code string) string {
	u := url.URL{Scheme: "http", Host: addr, Path: path, Fragment: "code=" + code}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}

	return u.String()
}
