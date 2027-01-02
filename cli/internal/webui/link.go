package webui

import (
	"net/url"
	"strings"
)

// The app's pages a command links to.
const (
	TasksPage = "tasks"
	HomePage  = "home"
)

// What those pages were called while addresses named no project, for OldLink.
const (
	OldTasksPage = "candidates"
	OldHomePage  = "now"
)

// Link is the address on addr of the page at parts, each one part of the
// path. The sign-in code is in its fragment, which reaches no server and no
// Referer.
func Link(addr, code string, parts ...string) string {
	esc := make([]string, len(parts))
	for i, p := range parts {
		esc[i] = url.PathEscape(p)
	}

	return "http://" + addr + "/" + strings.Join(esc, "/") + "#code=" + url.QueryEscape(code)
}

// PickLink is the page of the standup's pick id.
func PickLink(addr, code, id string) string { return Link(addr, code, "pick", id) }

// OldLink is Link for a daemon whose page has no names in its addresses and
// takes what it shows in the query. Such a daemon runs on for a while after
// an update.
func OldLink(addr, code, path string, q url.Values) string {
	return (&url.URL{Scheme: "http", Host: addr, Path: path, RawQuery: q.Encode(), Fragment: "code=" + code}).String()
}
