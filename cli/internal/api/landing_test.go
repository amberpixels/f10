package api

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// Who may merge where the ceiling turns finish off: the person's own
// terminal as before, and a confirmed click in the dashboard once the project
// declares it. A tool's call and an unconfirmed one never do.
func TestLandingRefusal(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name string
		call landingCall
		want string // "" lets it land, else a word of the refusal
	}{
		{"no ceiling, the dashboard", landingCall{token: true}, ""},
		{"no ceiling, a tool", landingCall{token: true, mcp: true}, ""},
		{"ceiling, the terminal", landingCall{capped: true}, ""},
		{"ceiling, the terminal, declared", landingCall{capped: true, declared: true}, ""},
		{
			"ceiling, the dashboard, not declared",
			landingCall{capped: true, token: true, confirmed: true},
			"does not count the dashboard's Finish",
		},
		{
			"ceiling, a tool on the tailnet, not declared",
			landingCall{capped: true, token: true, mcp: true},
			"does not count the dashboard's Finish",
		},
		{
			"ceiling, a tool on the socket, not declared",
			landingCall{capped: true, mcp: true},
			"does not count the dashboard's Finish",
		},
		{
			"declared, a tool on the tailnet",
			landingCall{capped: true, declared: true, token: true, mcp: true, confirmed: true},
			"never a tool's call",
		},
		{
			"declared, a tool on the socket",
			landingCall{capped: true, declared: true, mcp: true, confirmed: true},
			"never a tool's call",
		},
		{
			"declared, the dashboard, unconfirmed",
			landingCall{capped: true, declared: true, token: true},
			"names no head a person confirmed",
		},
		{"declared, the dashboard, confirmed", landingCall{capped: true, declared: true, token: true, confirmed: true}, ""},
	} {
		err := landingRefusal(edition.Default, c.call)

		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.want != "" && err == nil:
			t.Errorf("%s: may land, want a refusal with %q", c.name, c.want)
		case c.want != "":
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "\nfix: ") {
				t.Errorf("%s: err = %q, want %q and a fix line", c.name, err, c.want)
			}

			if connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Errorf("%s: code = %v", c.name, connect.CodeOf(err))
			}
		}
	}
}

// A blank confirm_head is no confirmation: the handler trims it once, for
// the ceiling's rule and for the pin alike.
func TestConfirmedCall(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		head    string
		preview bool
		want    bool
	}{
		{"", false, false},
		{strings.TrimSpace("  "), false, false},
		{"h3ad", false, true},
		{"", true, true},
	} {
		if got := confirmedCall(c.head, c.preview); got != c.want {
			t.Errorf("confirmedCall(%q, %v) = %v", c.head, c.preview, got)
		}
	}
}
