package state

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// editionOKExt holds the editions a session's user confirmed running past:
// a repo claimed by one of them asks no more in that session.
const editionOKExt = ".edition-ok"

func editionOKPath(dir, session string) string {
	return filepath.Join(dir, unsafe.ReplaceAllString(session, "_")+editionOKExt)
}

// ConfirmEdition records that session's user chose to run in a repo name
// claims, one name per line.
func ConfirmEdition(dir, session, name string) error {
	if dir == "" || session == "" || name == "" || EditionConfirmed(dir, session, name) {
		return nil
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	f, err := os.OpenFile(editionOKPath(dir, session), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.WriteString(name + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return err
}

// EditionConfirmed reports whether session's user already confirmed name.
func EditionConfirmed(dir, session, name string) bool {
	if dir == "" || session == "" || name == "" {
		return false
	}

	b, err := os.ReadFile(editionOKPath(dir, session))
	if err != nil {
		return false
	}

	return slices.Contains(strings.Fields(string(b)), name)
}
