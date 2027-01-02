// Package projectname gives each project the short name f10 web's addresses
// use, such as widgets in /widgets/home, and finds the project a name means.
package projectname

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// A Project is one main checkout. Two clones of a repository are two
// projects, because each has its own storage.
type Project struct {
	// ID is the project id, such as github.com/acme/widgets, or a path when
	// the checkout has no remote elsewhere.
	ID string `json:"id"`
	// Dir is the main checkout.
	Dir string `json:"dir"`
}

// reserved are the first words of the app's own addresses, today's and the
// ones it had before addresses named a project. f10 web's tests compare them
// with its own list.
var reserved = map[string]bool{
	"assets": true, "design": true, "frame": true, "pick": true,
	"agents": true, "artifact": true, "audit": true, "audits": true, "board": true,
	"candidates": true, "capture": true, "changes": true, "day": true, "demo": true,
	"explain": true, "explains": true, "finished": true, "inbox": true, "now": true,
	"project": true, "records": true, "servers": true, "settings": true, "start": true,
	"task": true, "tasks": true,
}

// kept are words the app took once projects could have them as names. None is
// given to a project any more, and Match still finds one by them, so a saved
// /apps/now goes on working.
var kept = map[string]bool{
	"apps": true, "artifacts": true, "home": true, "notifications": true,
}

// hashLen is how much of its path's hash tells two clones apart.
const hashLen = 6

// Forms are the names p can go by, shortest first. The first is its
// repository's name. The next has the owner in front, and the last a hash of
// its path too. home is the user's home folder, whose name is the person's
// and is never used.
func Forms(p Project, home string) []string {
	return slices.DeleteFunc(known(p, home), func(f string) bool { return kept[f] })
}

// known is Forms with the words p could once go by.
func known(p Project, home string) []string {
	name, owner := filepath.Base(p.Dir), ""

	if parts := strings.Split(p.ID, "/"); hosted(p.ID) && len(parts) > 1 {
		name, owner = parts[len(parts)-1], strings.Join(parts[1:len(parts)-1], "-")
	} else if p.Dir == home {
		name = "home"
	} else if parent := filepath.Dir(p.Dir); parent != home && parent != filepath.Dir(parent) {
		owner = filepath.Base(parent)
	}

	name = slug(name)
	if name == "" {
		name = "unnamed"
	}

	long := name
	if owner = slug(owner); owner != "" {
		long = owner + "-" + name
	}

	sum := sha256.Sum256([]byte(p.Dir))
	forms := []string{name, long, long + "-" + hex.EncodeToString(sum[:])[:hashLen]}

	return slices.DeleteFunc(slices.Compact(forms), func(f string) bool { return reserved[f] })
}

// hosted says id names a repository on a host, not a path on this machine.
func hosted(id string) bool {
	return id != "" && !filepath.IsAbs(id) && !strings.HasPrefix(id, ".")
}

// slug writes s in lower case with a hyphen for every character but a
// letter, a digit, _ and -. A name with no dot is never taken for a file.
func slug(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			return unicode.ToLower(r)
		}

		return '-'
	}, s)

	return strings.Trim(s, "-")
}

// Names is each project's name by its checkout: the first of its forms that
// no other project has in any form.
func Names(ps []Project, home string) map[string]string {
	owners := map[string]int{}
	forms := make([][]string, len(ps))

	for i, p := range ps {
		forms[i] = Forms(p, home)
		for _, f := range forms[i] {
			owners[f]++
		}
	}

	out := make(map[string]string, len(ps))

	for i, p := range ps {
		// the last form holds the path's hash, so it is the project's own
		out[p.Dir] = forms[i][len(forms[i])-1]

		if j := slices.IndexFunc(forms[i], func(f string) bool { return owners[f] == 1 }); j >= 0 {
			out[p.Dir] = forms[i][j]
		}
	}

	return out
}

// Match is every project that has name among its forms, so a longer form
// goes on working once the clash that called for it is gone. So does a name from
// before the app took its word.
func Match(ps []Project, home, name string) []Project {
	name = strings.ToLower(name)

	var out []Project

	for _, p := range ps {
		if slices.Contains(known(p, home), name) {
			out = append(out, p)
		}
	}

	return out
}
