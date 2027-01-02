package web

import (
	"context"
	"errors"
	"testing"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/seam"
)

// The link names the project and carries the code in its fragment, never in
// the query. A daemon from before names gets the checkout's path instead.
func TestLink(t *testing.T) {
	names := map[string]string{"/code/widgets": "widgets", "/code/größe": "größe"}
	seam.Swap(t, &nameOf, func(_ context.Context, _, dir string) (string, error) { return names[dir], nil })

	const at = "http://127.0.0.1:7411"

	for _, c := range []struct {
		name, main string
		now, older bool
		want       string
	}{
		{"a checkout", "/code/widgets", false, false, at + "/widgets/tasks#code=abc"},
		{"Home", "/code/widgets", true, false, at + "/widgets/home#code=abc"},
		{"a name outside ASCII", "/code/größe", true, false, at + "/gr%C3%B6%C3%9Fe/home#code=abc"},
		{"no project", "", false, false, at + "/#code=abc"},
		{"Home, no project", "", true, false, at + "/#code=abc"},
		{"a folder that is no project", "/tmp", false, false, at + "/#code=abc"},
		{"an older daemon", "/my code/widgets", false, true, at + "/candidates?p=%2Fmy+code%2Fwidgets#code=abc"},
		{"Home on an older daemon", "/code/widgets", true, true, at + "/now?p=%2Fcode%2Fwidgets#code=abc"},
	} {
		d := daemon.Dashboard{Addr: "127.0.0.1:7411", Code: "abc", NamesProjects: !c.older}
		if got, err := link(t.Context(), "", d, c.main, c.now); err != nil || got != c.want {
			t.Errorf("%s: link = %s, %v, want %s", c.name, got, err, c.want)
		}
	}
}

func TestLinkSaysWhyAProjectHasNoName(t *testing.T) {
	seam.Swap(
		t,
		&nameOf,
		func(context.Context, string, string) (string, error) { return "", errors.New("the daemon stopped") },
	)

	if _, err := link(t.Context(), "", daemon.Dashboard{NamesProjects: true}, "/code/widgets", false); err == nil {
		t.Error("a name that could not be asked for gave a link and no error")
	}
}
