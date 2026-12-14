package edition

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// rootFile records an edition's plugin root in its per-user dir. The daemon,
// the batch child, MCP and the remote service have no root of their own, so
// they find the edition's baked layer through it.
const rootFile = "plugin-root"

// RecordRoot records root as e's plugin root, when root's marker names e and
// the record does not hold it already. A failure is ignored: a process with
// its own root never reads the record.
func RecordRoot(home string, e Edition, root string) {
	if home == "" || root == "" {
		return
	}

	if m, err := ReadMarker(root); err != nil || m.Name != e.Name() {
		return
	}

	path := filepath.Join(e.StateHome(home), rootFile)
	if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) == root {
		return
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return
	}

	// by rename, so a reader never meets a half-written record
	tmp, err := os.CreateTemp(filepath.Dir(path), rootFile+".")
	if err != nil {
		return
	}

	_, werr := tmp.WriteString(root + "\n")
	if cerr := tmp.Close(); werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// BakedDir is the instructions layer e's plugin carries, "" when it bakes
// none or was never run on this machine. processRoot is this process's own
// plugin root, used when its marker names e, else the recorded root is read.
// The second result says a recorded root is gone, because reading a repo
// without its baked facts would run the wrong flow in silence.
func BakedDir(e Edition, processRoot, home string) (string, string) {
	root := ""

	if processRoot != "" {
		if m, err := ReadMarker(processRoot); err == nil && m.Name == e.Name() {
			root = processRoot
		}
	}

	if root == "" {
		if home == "" {
			return "", ""
		}

		record := filepath.Join(e.StateHome(home), rootFile)

		data, err := os.ReadFile(record)

		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", "" // the edition never ran on this machine
		case err != nil:
			return "", fmt.Sprintf("the %s edition's plugin root record: %v", e.Name(), err)
		}

		if root = strings.TrimSpace(string(data)); root == "" {
			return "", fmt.Sprintf(
				"the %s edition's plugin root record %s is empty, so what it bakes in cannot be read; "+
					"run any %s command from a session of the installed plugin, which writes it again",
				e.Name(), record, e.CLI(),
			)
		}
	}

	m, err := ReadMarker(root)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Sprintf(
			"the %s edition's plugin at %s is gone, so what it bakes in cannot be read; "+
				"run any %s command from a session of the installed plugin, which records where it is now",
			e.Name(), root, e.CLI(),
		)
	case err != nil:
		return "", fmt.Sprintf("the %s edition's plugin at %s: %v", e.Name(), root, err)
	case m.Name != e.Name() || !m.Baked:
		return "", ""
	}

	return filepath.Join(root, instructionsDir), ""
}

// BakedLayer is the label the edition's instructions layer loads under.
const BakedLayer = "edition"
