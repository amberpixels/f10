package services

import (
	"bytes"
	"os"
	"regexp"
	"sync"
)

// LogLimit is the size past which a run's log is moved aside. One earlier
// file is kept, so a long-running server's log stays bounded.
const LogLimit = 10 << 20

// EarlierLog is where a log past its limit goes.
func EarlierLog(log string) string { return log + ".1" }

// A logFile is a run's log: it appends, moves the file aside at limit, and
// tells seen about the first line that matches a pattern.
type logFile struct {
	path  string
	limit int64

	mu   sync.Mutex
	f    *os.File
	size int64
	// match is the ready pattern, nil once it matched or when there is none
	match *regexp.Regexp
	seen  func()
	line  []byte // the unfinished last line, for the pattern
}

func openLog(path string, limit int64) (*logFile, error) {
	// the path is a run's own folder under the project's storage
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // see above
	if err != nil {
		return nil, err
	}

	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()

		return nil, err
	}

	return &logFile{path: path, limit: limit, f: f, size: fi.Size()}, nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.size+int64(len(p)) > l.limit && l.size > 0 {
		l.rotate()
	}

	n, err := l.f.Write(p)
	l.size += int64(n)

	l.scan(p)

	return n, err
}

// maxLine bounds the unfinished line kept for the pattern.
const maxLine = 64 << 10

func (l *logFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.f.Close()
}

// watch calls seen once, on the first line that matches re.
func (l *logFile) watch(re *regexp.Regexp, seen func()) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.match, l.seen = re, seen
}

// rotate moves the log aside and starts a new one. A failure keeps writing
// to the old file: a log past its limit is better than a lost one.
func (l *logFile) rotate() {
	if err := os.Rename(l.path, EarlierLog(l.path)); err != nil {
		return
	}

	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}

	_ = l.f.Close()
	l.f, l.size = f, 0
}

func (l *logFile) scan(p []byte) {
	if l.match == nil {
		return
	}

	l.line = append(l.line, p...)

	for {
		i := bytes.IndexByte(l.line, '\n')
		if i < 0 {
			break
		}

		if l.match.Match(l.line[:i]) {
			l.matched()

			return
		}

		l.line = l.line[i+1:]
	}

	if len(l.line) > maxLine {
		l.line = l.line[len(l.line)-maxLine:]
	}
}

func (l *logFile) matched() {
	seen := l.seen
	l.match, l.seen, l.line = nil, nil, nil

	if seen != nil {
		go seen()
	}
}
