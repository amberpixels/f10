// Package transient reads the store of tasks kept only on this machine:
// where a task's file is, and the tracker task it was promoted to. The
// files themselves are a files source's (tasksource).
package transient

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/storage"
)

// The frontmatter keys a promotion writes.
const (
	// KeyPromoted names the tracker task the transient became.
	KeyPromoted = "promoted"
	// KeyPromoting marks a create whose outcome is unknown, so a rerun never
	// creates a second public task.
	KeyPromoting = "promoting"
	// Unknown is KeyPromoting's value.
	Unknown = "unknown"
	// KeyAssign marks a promoted task the default assignee is still owed to,
	// so a rerun after an interrupt writes it.
	KeyAssign = "assign"
	// AssignDefault is KeyAssign's value.
	AssignDefault = "default"
	// StatusExpired is an idea archived for being idle. It still reads.
	StatusExpired = "expired"
)

var fileRE = regexp.MustCompile(`^(\d+)(?:-[^/]*)?\.md$`)

// Dir is the live directory, and Archive where a closed, promoted or
// expired task's file moves.
func Dir(root storage.Root) string { return root.Transient() }

// Archive is the directory finished transient tasks are read from.
func Archive(root storage.Root) string { return storage.ArchiveOf(root.Transient()) }

// Counter is the number in a transient id or number: 12 for `FT-T12`.
func Counter(id string) (int, bool) {
	number := id[strings.LastIndexByte(id, '-')+1:]
	if len(number) < 2 || (number[0] != 'T' && number[0] != 't') {
		return 0, false
	}

	n, err := strconv.Atoi(number[1:])

	return n, err == nil && n >= 0
}

// File is the task's file, live or archived, "" for none.
func File(root storage.Root, id string) string {
	want, ok := Counter(id)
	if !ok || root == "" {
		return ""
	}

	for _, dir := range []string{Dir(root), Archive(root)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, e := range entries {
			m := fileRE.FindStringSubmatch(e.Name())
			if e.IsDir() || m == nil {
				continue
			}

			if n, err := strconv.Atoi(m[1]); err == nil && n == want {
				return filepath.Join(dir, e.Name())
			}
		}
	}

	return ""
}

// Promoted is the tracker id the task's file names, "" for none.
func Promoted(root storage.Root, id string) string { return Meta(File(root, id), KeyPromoted) }

// Meta is a scalar of the file's frontmatter, "" when absent. It reads the
// lines itself, so a lookup on every reference costs no YAML parse.
func Meta(path, key string) string {
	if path == "" {
		return ""
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}

	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}

		if v, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}

	return ""
}

// Aliases maps each promoted transient id of the store to its tracker id,
// for a reader that folds a task's old events into the task it became.
func Aliases(root storage.Root, prefix string) map[string]string {
	out := map[string]string{}

	if root == "" {
		return out
	}

	for _, dir := range []string{Dir(root), Archive(root)} {
		for id, path := range filesIn(dir, prefix) {
			if to := Meta(path, KeyPromoted); to != "" {
				out[id] = to
			}
		}
	}

	return out
}

// Live is each task file of the live directory by its id: the tasks not
// yet closed, promoted or expired.
func Live(root storage.Root, prefix string) map[string]string {
	if root == "" {
		return map[string]string{}
	}

	return filesIn(Dir(root), prefix)
}

// filesIn is each task file of dir by the id it holds.
func filesIn(dir, prefix string) map[string]string {
	out := map[string]string{}

	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		m := fileRE.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}

		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}

		id := "T" + strconv.Itoa(n)
		if prefix != "" {
			id = prefix + "-" + id
		}

		out[id] = filepath.Join(dir, e.Name())
	}

	return out
}
