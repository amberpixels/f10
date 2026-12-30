package main

import (
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amberpixels/f10/cli/internal/lab"
)

// The page bundle is built from ts/web/src/report into page/app by
// `just web::build`. It is not committed, so a plain Go build may lack it.
//
//go:embed all:page
var pageFiles embed.FS

const (
	pageFile = "index.html"
	// maxPageText and maxTreeText keep a page small enough for a browser to
	// open, whether from one large file or many small ones. A file past
	// either limit is listed without its text.
	maxPageText = 512 << 10
	maxTreeText = 8 << 20
)

// A pagePayload is what a page renders, injected as JSON. A run page's is
// its report and run folder, nearly as the folder holds them, because the
// page derives the timeline and the step replay itself.
type pagePayload struct {
	Kind string      `json:"kind"` // "run" or "set"
	Run  *runPayload `json:"run,omitempty"`
	Set  *setPayload `json:"set,omitempty"`
}

type runPayload struct {
	Report   Report          `json:"report"`
	Scenario json.RawMessage `json:"scenario,omitempty"` // inputs/scenario.json as written
	Task     string          `json:"task,omitempty"`
	Project  string          `json:"project,omitempty"`
	// Transcript is transcript.jsonl line for line. Times, CostUSD and
	// Estimated align with it. The running cost is the live view's rule,
	// computed here so its price table has one home.
	Transcript []string  `json:"transcript"`
	Times      []int64   `json:"times"`
	CostUSD    []float64 `json:"cost_usd"`
	Estimated  []bool    `json:"estimated"`
	// Plumbing is the ids of the calls the runner counts as f10 plumbing,
	// so the page marks them without a copy of the rules.
	Plumbing []string            `json:"plumbing"`
	Diff     string              `json:"diff"`
	Before   map[string]pageText `json:"before"`
	After    map[string]pageText `json:"after"`
}

// A pageText is one file of a tree. Skip says why Text is empty: "binary",
// "large" or "link". An empty Skip with empty Text is an empty file.
type pageText struct {
	Text string `json:"text,omitempty"`
	Size int64  `json:"size"`
	Skip string `json:"skip,omitempty"`
}

type setPayload struct {
	Name string   `json:"name"`
	Runs []setRun `json:"runs"`
}

// A setRun is one report of the set. Page is its page relative to the
// set's directory, empty for a report with no run folder.
type setRun struct {
	File   string `json:"file"`
	Report Report `json:"report"`
	Page   string `json:"page,omitempty"`
}

// runPayloadFor reads the report at path and the run folder it names.
func runPayloadFor(path string) (*runPayload, string, error) {
	rep, err := readReport(path)
	if err != nil {
		return nil, "", err
	}

	if rep.RunDir == "" {
		return nil, "", fmt.Errorf("%s predates run folders", filepath.Base(path))
	}

	dir := filepath.Join(filepath.Dir(path), rep.RunDir)
	p := &runPayload{Report: rep}

	if body, err := os.ReadFile(filepath.Join(dir, inputsDir, "scenario.json")); err == nil && json.Valid(body) {
		p.Scenario = body
	}

	p.Task = readOptional(filepath.Join(dir, inputsDir, "task.md"))
	p.Project = readOptional(filepath.Join(dir, inputsDir, "project.md"))
	p.Diff = readOptional(filepath.Join(dir, diffFile))

	if err := p.readTranscript(dir); err != nil {
		return nil, "", err
	}

	trees, err := readPageTrees(filepath.Join(dir, beforeDir), filepath.Join(dir, afterDir))
	if err != nil {
		return nil, "", err
	}

	p.Before, p.After = trees[0], trees[1]

	return p, dir, nil
}

// readTranscript keeps every line, a bad one included, so the times stay
// aligned. A run that errored before its first turn has none.
func (p *runPayload) readTranscript(dir string) error {
	lines, err := lab.ReadTranscript(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(lines) == 0) {
		p.Transcript, p.Times, p.CostUSD, p.Estimated = []string{}, []int64{}, []float64{}, []bool{}
		p.Plumbing = []string{}

		return nil
	}

	if err != nil {
		return err
	}

	var (
		prog   progress
		events []event
		at     []int64
	)

	for _, l := range lines {
		var e event
		if json.Unmarshal([]byte(l.Text), &e) == nil {
			prog.apply(e)
			events, at = append(events, e), append(at, l.AtMS)
		}

		cost, est := prog.CostUSD()
		p.Transcript = append(p.Transcript, l.Text)
		p.Times = append(p.Times, l.AtMS)
		p.CostUSD = append(p.CostUSD, math.Round(cost*1e4)/1e4)
		p.Estimated = append(p.Estimated, est)
	}

	_, ids := plumbingOf(events, at)
	p.Plumbing = slices.Sorted(maps.Keys(ids))
	if p.Plumbing == nil {
		p.Plumbing = []string{}
	}

	return nil
}

func readOptional(path string) string {
	body, _ := os.ReadFile(path)

	return string(body)
}

// readPageTrees is each tree's files by slash path. A missing tree, as after
// a setup error, is empty. The walk stays inside each root, so a link the run
// left is listed, never followed. The text budget is decided per path across
// the trees, so a file shows its text in all of them or in none. Otherwise an
// untouched file near the cap would read as modified.
func readPageTrees(roots ...string) ([]map[string]pageText, error) {
	type tree struct {
		root  *os.Root
		files map[string]pageText
		total int64
	}

	trees := make([]*tree, len(roots))
	paths := map[string]bool{}

	defer func() {
		for _, t := range trees {
			if t != nil && t.root != nil {
				_ = t.root.Close()
			}
		}
	}()

	for i, dir := range roots {
		t := &tree{files: map[string]pageText{}}
		trees[i] = t

		r, err := os.OpenRoot(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return nil, err
		}

		t.root = r

		err = fs.WalkDir(r.FS(), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}

			info, err := d.Info()
			if err != nil {
				return err
			}

			f := pageText{Size: info.Size()}
			if d.Type()&fs.ModeSymlink != 0 {
				f.Skip = "link"
			}

			t.files[path], paths[path] = f, true

			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	for _, path := range slices.Sorted(maps.Keys(paths)) {
		large := false

		for _, t := range trees {
			if f, ok := t.files[path]; ok && f.Skip == "" {
				large = large || f.Size > maxPageText || t.total+f.Size > maxTreeText
			}
		}

		for _, t := range trees {
			f, ok := t.files[path]
			if !ok || f.Skip != "" {
				continue
			}

			if large {
				f.Skip = "large"
			} else {
				body, err := t.root.ReadFile(path)
				if err != nil {
					return nil, err
				}

				if !utf8.Valid(body) || slices.Contains(body, 0) {
					f.Skip = "binary"
				} else {
					f.Text = string(body)
					t.total += f.Size
				}
			}

			t.files[path] = f
		}
	}

	out := make([]map[string]pageText, len(trees))
	for i, t := range trees {
		out[i] = t.files
	}

	return out, nil
}

// writePage writes the page into dir as one self-contained file: the
// stylesheet, the payload and the script inline, so it opens from file://.
// With no bundle the page says so and still holds the data, because a run
// that cost money must not fail over its page.
func writePage(dir, title string, payload pagePayload) error {
	data, err := json.Marshal(payload) // escapes <, so no payload text closes its tag
	if err != nil {
		return err
	}

	js, jsErr := pageFiles.ReadFile("page/app/page.js")
	css, cssErr := pageFiles.ReadFile("page/app/page.css")

	app := ""
	if jsErr != nil || cssErr != nil {
		app = "<p>The report page is not built into this binary. In the f10 checkout, with Node installed, " +
			"run <code>just eval html</code> with this report's directory.</p>"
	}

	var b strings.Builder

	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<meta name=\"color-scheme\" content=\"light dark\">\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", html.EscapeString(title))
	fmt.Fprintf(&b, "<style>%s</style>\n", strings.ReplaceAll(string(css), "</style", `<\/style`))
	fmt.Fprintf(&b, "</head>\n<body>\n<div id=\"app\">%s</div>\n", app)
	fmt.Fprintf(&b, "<script type=\"application/json\" id=\"f10-page\">%s</script>\n", data)
	fmt.Fprintf(&b, "<script>%s</script>\n", strings.ReplaceAll(string(js), "</script", `<\/script`))
	b.WriteString("</body>\n</html>\n")

	return os.WriteFile(filepath.Join(dir, pageFile), []byte(b.String()), 0o644) //nolint:gosec // a page to open
}

// writeRunPage writes the page of the report at path into its run folder.
func writeRunPage(path string) error {
	p, dir, err := runPayloadFor(path)
	if err != nil {
		return err
	}

	title := p.Report.Scenario
	if p.Report.Arm != "" {
		title = p.Report.Arm + " · " + title
	}

	if p.Report.Agent != "" {
		title += " (" + p.Report.Agent + ")"
	}

	return writePage(dir, title, pagePayload{Kind: "run", Run: p})
}

// writeSetIndex writes dir's index.html, a row per report there.
func writeSetIndex(dir string) error {
	entries, err := lab.ReadSet(dir)
	if err != nil {
		return err
	}

	set := &setPayload{Name: filepath.Base(dir), Runs: []setRun{}}

	for _, e := range entries {
		var rep Report
		if json.Unmarshal(e.Summary, &rep) != nil || rep.Scenario == "" {
			continue
		}

		r := setRun{File: e.File, Report: rep}
		if rep.RunDir != "" {
			if _, err := os.Stat(filepath.Join(dir, rep.RunDir, pageFile)); err == nil {
				r.Page = rep.RunDir + "/" + pageFile
			}
		}

		set.Runs = append(set.Runs, r)
	}

	// the glob sorts by name, which puts repeat 10 before repeat 2
	slices.SortStableFunc(set.Runs, func(a, b setRun) int {
		x, y := a.Report, b.Report

		return cmp.Or(
			cmp.Compare(x.Scenario, y.Scenario),
			cmp.Compare(slices.Index(armOrder, x.Arm), slices.Index(armOrder, y.Arm)),
			cmp.Compare(x.Agent, y.Agent),
			cmp.Compare(x.Repeat, y.Repeat),
		)
	})

	return writePage(dir, set.Name+" eval runs", pagePayload{Kind: "set", Set: set})
}

// htmlMain rebuilds a report set's pages from its run folders, then its
// index, so a change to the page never needs a re-run.
func htmlMain(w io.Writer, root string, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: f10eval html <report-dir>")
	}

	dir := resolveDir(root, args[0])
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a report directory", args[0])
	}

	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return err
	}

	var errs []error

	for _, name := range names {
		rep, err := readReport(name)
		if err != nil || rep.Scenario == "" || rep.RunDir == "" {
			continue
		}

		if err := writeRunPage(name); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(name), err))

			continue
		}

		fmt.Fprintln(w, filepath.Join(dir, rep.RunDir, pageFile))
	}

	if err := writeSetIndex(dir); err != nil {
		errs = append(errs, err)
	} else {
		fmt.Fprintln(w, filepath.Join(dir, pageFile))
	}

	return errors.Join(errs...)
}
