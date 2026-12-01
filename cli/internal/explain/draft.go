package explain

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/archive"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// DraftSuffix ends every draft's name: `<key>.draft.md` beside `<key>.md`.
const DraftSuffix = ".draft.md"

// A Draft is the whole explanation. It opens with a `# ` title and the
// subject block, then holds the beats, each under a `## <n>` heading.
type Draft struct {
	Title  string
	Header string
	Beats  []string
}

var beatHeading = regexp.MustCompile(`^##\s+\d+\s*$`)

// Parse reads a draft. A `## <n>` inside a code fence is the beat's text,
// not a new beat, so fences are tracked line by line.
func Parse(text string) Draft {
	var (
		d      Draft
		header []string
		beat   []string
		inBeat bool
		fence  string
	)

	flush := func() {
		if inBeat {
			d.Beats = append(d.Beats, strings.TrimSpace(strings.Join(beat, "\n")))
		}

		beat = nil
	}

	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)

		if fence == "" && beatHeading.MatchString(line) {
			flush()

			inBeat = true

			continue
		}

		if f := fenceOf(trimmed); f != "" {
			switch {
			case fence == "":
				fence = f
			case strings.HasPrefix(trimmed, fence) && strings.TrimLeft(trimmed, fence[:1]) == "":
				fence = ""
			}
		}

		switch {
		case inBeat:
			beat = append(beat, line)
		case d.Title == "" && len(header) == 0 && strings.HasPrefix(line, "# "):
			d.Title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
		default:
			header = append(header, line)
		}
	}

	flush()

	d.Header = strings.TrimSpace(strings.Join(header, "\n"))

	return d
}

// fenceOf is the run of backticks or tildes that opens or closes a code
// fence on this line, "" when the line is no fence.
func fenceOf(trimmed string) string {
	for _, c := range []string{"`", "~"} {
		n := len(trimmed) - len(strings.TrimLeft(trimmed, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}

	return ""
}

// Render writes the draft back, the beats numbered from 1 in their order.
func (d Draft) Render() string {
	var b strings.Builder

	if d.Title != "" {
		b.WriteString("# " + d.Title + "\n\n")
	}

	if d.Header != "" {
		b.WriteString(d.Header + "\n\n")
	}

	for i, beat := range d.Beats {
		b.WriteString("## " + strconv.Itoa(i+1) + "\n\n" + beat + "\n\n")
	}

	return strings.TrimRight(b.String(), "\n") + "\n"
}

// A QA is one question the reader asked and the answer it got.
type QA struct {
	Question string
	Answer   string
}

// A Shown beat is one the reader saw, with the questions asked after it.
type Shown struct {
	Beat string
	QAs  []QA
}

// Record is the record's text: the title, the beats shown, and each
// question with its answer after the beat it followed. A read that stopped
// short of total beats ends with a line saying how far it got, because the
// draft that held the rest is deleted.
func Record(title string, shown []Shown, total int) string {
	var b strings.Builder

	b.WriteString("# " + title + "\n\n")

	for _, s := range shown {
		b.WriteString(s.Beat + "\n\n")

		for _, qa := range s.QAs {
			b.WriteString("> Q: " + qa.Question + "\n\n" + qa.Answer + "\n\n")
		}
	}

	if len(shown) < total {
		b.WriteString("_Read " + strconv.Itoa(len(shown)) + " of " + strconv.Itoa(total) + " beats._\n")
	}

	return strings.TrimRight(b.String(), "\n") + "\n"
}

// KeyOf is the key a draft path names, an error for a path that is no draft.
func KeyOf(draft string) (string, error) {
	base := filepath.Base(draft)
	if !strings.HasSuffix(base, DraftSuffix) || base == DraftSuffix {
		return "", fmt.Errorf("%s is not a paced explain draft (<key>%s)", draft, DraftSuffix)
	}

	return strings.TrimSuffix(base, DraftSuffix), nil
}

// Finish writes the record beside the draft and deletes the draft. A record
// already there is archived first, so a second run on a subject keeps the
// first one's.
func Finish(draft, record string) (string, error) {
	key, err := KeyOf(draft)
	if err != nil {
		return "", err
	}

	dir := filepath.Dir(draft)
	path := filepath.Join(dir, key+".md")

	if fsx.Exists(path) {
		archived := storage.ArchiveOf(dir)
		if err := os.MkdirAll(archived, 0o750); err != nil {
			return "", fmt.Errorf("archiving %s: %w", path, err)
		}

		if err := os.Rename(path, archive.FreeArchiveName(archived, key)); err != nil {
			return "", fmt.Errorf("archiving %s: %w", path, err)
		}
	}

	if err := os.WriteFile(path, []byte(record), 0o600); err != nil {
		return "", fmt.Errorf("writing the record: %w", err)
	}

	if err := os.Remove(draft); err != nil && !os.IsNotExist(err) {
		return path, fmt.Errorf("removing the draft: %w", err)
	}

	return path, nil
}
