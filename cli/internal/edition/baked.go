package edition

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// rootFile records an edition's plugin root in its state dir. The daemon,
// the batch child, MCP and the remote service have no root of their own, so
// they find the edition's baked layer through it. The name carries the
// edition, because F10_STATE_DIR is one dir for every edition, and ends in
// an extension no session file has, so the state prune never takes it.
const rootFile = ".plugin-root"

// bakedLine is the record's second line when the root's build bakes facts
// in. Without it a reader never looks at the root, so a root that is gone
// stops only an edition that needs it.
const bakedLine = "baked"

func rootRecord(dir string, e Edition) string { return filepath.Join(dir, e.Name()+rootFile) }

// RecordRoot records root as e's plugin root in dir, e's state dir, with
// whether its build bakes facts in, unless the record holds both already. It
// writes when root's marker names e. A failure is ignored: a process with its
// own root never reads the record.
func RecordRoot(dir string, e Edition, root string) {
	if dir == "" || root == "" {
		return
	}

	m, err := ReadMarker(root)
	if err != nil || m.Name != e.Name() {
		return
	}

	want := root + "\n"
	if m.Baked {
		want += bakedLine + "\n"
	}

	path := rootRecord(dir, e)
	if data, err := os.ReadFile(path); err == nil && string(data) == want {
		return
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return
	}

	// by rename, so a reader never meets a half-written record
	tmp, err := os.CreateTemp(dir, e.Name()+rootFile+".")
	if err != nil {
		return
	}

	_, werr := tmp.WriteString(want)
	if cerr := tmp.Close(); werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// BakedDir is the instructions layer e's plugin carries, "" when it bakes
// none or was never run on this machine. processRoot is this process's own
// plugin root, used when its marker names e, else the root recorded in dir,
// e's state dir, is read. The second result says a recorded root that bakes
// is gone, because reading a repo without its baked facts would run the
// wrong flow in silence.
func BakedDir(e Edition, processRoot, dir string) (string, string) {
	root := ""

	if processRoot != "" {
		if m, err := ReadMarker(processRoot); err == nil && m.Name == e.Name() {
			root = processRoot
		}
	}

	if root == "" {
		if dir == "" {
			return "", ""
		}

		record := rootRecord(dir, e)

		data, err := os.ReadFile(record)

		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", "" // the edition never ran on this machine
		case err != nil:
			return "", fmt.Sprintf("the %s edition's plugin root record: %v", e.Name(), err)
		}

		var baked string

		root, baked, _ = strings.Cut(string(data), "\n")
		if root = strings.TrimSpace(root); root == "" {
			return "", fmt.Sprintf(
				"the %s edition's plugin root record %s is empty, so what it bakes in cannot be read; "+
					"run any %s command from a session of the installed plugin, which writes it again",
				e.Name(), record, e.CLI(),
			)
		}

		if strings.TrimSpace(baked) != bakedLine {
			return "", ""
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
