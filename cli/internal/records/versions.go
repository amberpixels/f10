package records

import (
	"path"
	"strings"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// Versions is every record of the explain r is one of, newest first, or nil
// when it was written once.
func Versions(root storage.Root, r Record) ([]Record, error) {
	recs, err := List(root, Filter{Kind: Explain})

	for _, group := range grouped(recs) {
		if len(group) < 2 {
			continue
		}

		for _, v := range group {
			if v.Name == r.Name {
				return group, err
			}
		}
	}

	return nil, err
}

// latest is recs, newest first, with only the newest version of each explain.
func latest(recs []Record) []Record {
	groups := grouped(recs)
	out := make([]Record, len(groups))

	for i, group := range groups {
		out[i] = group[0]
	}

	return out
}

// grouped is recs with the versions of one explain together, each group in the
// order of recs and the groups in the order of their first record. A record can
// share one key with one group and another with a second, which joins the two.
// An audit is a group of its own.
func grouped(recs []Record) [][]Record {
	// what each record is one with, down to the first record of its group
	first := make([]int, len(recs))
	root := func(i int) int {
		for first[i] != i {
			i = first[i]
		}

		return i
	}

	at := map[string]int{}

	for i, r := range recs {
		first[i] = i

		for _, key := range keysOf(r) {
			n, ok := at[key]
			if !ok {
				at[key] = i

				continue
			}

			a, b := root(i), root(n)
			first[max(a, b)] = min(a, b)
		}
	}

	var out [][]Record

	place := map[int]int{}

	for i, r := range recs {
		n, ok := place[root(i)]
		if !ok {
			n = len(out)
			place[root(i)] = n
			out = append(out, nil)
		}

		out[n] = append(out[n], r)
	}

	return out
}

// keysOf is what an explain's versions have in common. Two are versions of
// one when any key is the same. The daemon saves what an explain is about. A
// session does not, so its explain goes by its task and its subject. Paths
// are left out, since the model picks them afresh on each run. A question
// asked in other words is another explain.
func keysOf(r Record) []string {
	if r.Kind != Explain {
		return nil
	}

	fold := func(parts ...string) string {
		for i, p := range parts {
			parts[i] = strings.ToLower(strings.Join(strings.Fields(p), " "))
		}

		return strings.Join(parts, "\x00")
	}

	var keys []string

	about := r.Explain.About
	if about != "" {
		keys = append(keys, fold("about", about, r.Explain.Asked))
	}

	// two of a task's files can share a title, such as its plan and an earlier
	// one, so a file goes by what it is alone
	if !strings.HasPrefix(about, "file ") {
		keys = append(keys, fold("subject", r.Task, r.Subject, r.Explain.Asked))
	}

	// the old naming archived a record under the name its successor took
	if r.Explain.Subject == "" {
		name := path.Base(r.Name)
		if strings.HasPrefix(r.Name, storage.ArchiveDir+"/") {
			name = archivedNumber.ReplaceAllString(name, "")
		}

		keys = append(keys, fold("name", name))
	}

	return keys
}
