package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// The marks of a file that holds no text to hash.
const (
	Absent     = "absent"
	unreadable = "unreadable"
)

// A FileMark is a settings file with a mark of what is in it. The mark moves
// with the content alone, so a touched file keeps its mark.
type FileMark struct{ File, Mark string }

func markOf(data []byte, missing bool) string {
	if missing {
		return Absent
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:16])
}

// MarkFile is the mark of the file at path as it is now.
func MarkFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return unreadable
	}

	return markOf(data, err != nil)
}

// userFiles are the person's own files, in the order they are listed.
var userFiles = []string{
	facts.UserAgentsFile, facts.UserPacesFile, facts.UserInboxFile, facts.UserBoardFile,
	facts.UserStandupFile, facts.UserAtlasFile, facts.UserRemoteFile,
}

// Files are the files the settings of t's project are read from or written
// to, the missing ones included.
func Files(ctx context.Context, t *target.Target) []string {
	var out []string

	for _, l := range t.Layout.Layers {
		if l.Label != edition.BakedLayer {
			out = append(out, filepath.Join(l.Dir, projectFile))
		}
	}

	if main, err := mainOf(ctx, t); err == nil {
		if file := projectPath(main); !slices.Contains(out, file) {
			out = append(out, file)
		}
	}

	if dir, err := storage.UserFilesDir(); err == nil {
		for _, name := range userFiles {
			out = append(out, userPath(dir, name))
		}
	}

	return out
}

func marksOf(files []string) []FileMark {
	out := make([]FileMark, len(files))
	for i, f := range files {
		out[i] = FileMark{File: f, Mark: MarkFile(f)}
	}

	return out
}

const projectFile = "project.md"

// projectPath is the project.md a change of the project's settings goes to.
func projectPath(main *target.Target) string {
	return filepath.Join(main.Layout.StorageRoot.Instructions(), projectFile)
}

func userPath(dir, name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }

// mainOf is t's main checkout, t itself where it is one.
func mainOf(ctx context.Context, t *target.Target) (*target.Target, error) {
	if root := t.Layout.MainRoot; root != "" && root != t.Layout.CheckoutRoot {
		return target.At(ctx, root, false, "config")
	}

	return t, nil
}
