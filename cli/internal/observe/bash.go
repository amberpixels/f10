package observe

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/taskid"
)

var (
	issueURL = regexp.MustCompile(`https?://\S+?/` + forge.IssuePath + `\d+`)
	prURL    = regexp.MustCompile(`https?://\S+?/` + forge.PullPath + `\d+`)
	// `[main 1a2b3c4] subject`, `[main (root-commit) 1a2b3c4] subject`,
	// `[detached HEAD 1a2b3c4] subject`
	commitLine = regexp.MustCompile(`(?m)^\[(.+?) ([0-9a-f]{7,40})\] (.*)$`)
	// a ref git moved: fast-forward, forced or new; rejected (`!`) and
	// up-to-date (`=`) lines moved nothing
	pushedRef = regexp.MustCompile(
		`(?m)^ [ +*] (?:[0-9a-f]+\.{2,3}([0-9a-f]+)|\[new (?:branch|tag|reference)\])\s+((\S+) -> (\S+))`,
	)
	pushRemote = regexp.MustCompile(`(?m)^To (\S+)`)
	envAssign  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	// the first line `f10 task read` prints, a bundle's lead first
	readTitle = regexp.MustCompile(
		`^# ([A-Za-z][A-Za-z0-9_]*-(?:\d+|` + taskid.Transient + `)|` + taskid.Transient + `|#\d+):`,
	)
)

// projectLoaded opens the project load's output, which the overlays-only
// form does not print, so that form starts no step.
const projectLoaded = "=== f10 project @"

// Git runs git in dir and returns its stdout, trimmed.
type Git func(dir string, args ...string) (string, error)

// FromBash reads one Bash tool call. A creation, commit or push counts only
// with its evidence in the output, so failures and dry runs need no exit code;
// urls come from stdout alone: a refused `gh pr create` names a PR on stderr.
func FromBash(command, stdout, stderr string) []Observation {
	return FromBashIn(command, "", stdout, stderr, nil)
}

// FromBashIn is FromBash that also reads a commit or push whose output the
// command cut or silenced. It reads the repo the command acted on, which is
// the cwd, a `cd` before it, or `git -C`.
func FromBashIn(command, cwd, stdout, stderr string, git Git) []Observation {
	out := stdout + "\n" + stderr

	issues := issueURL.FindAllString(stdout, -1)
	prs := prURL.FindAllString(stdout, -1)
	commits := commitLine.FindAllStringSubmatch(stdout, -1)
	g := gitReader{run: git, now: time.Now()}

	var obs []Observation

	dir := cwd

	for _, words := range Segments(command) {
		words = stripPrefix(words)
		if len(words) == 0 {
			continue
		}

		switch name := filepath.Base(words[0]); name {
		case "cd", "pushd":
			dir = cdTarget(dir, words[1:])
		case "gh", "glab":
			obs = append(obs, hostCreate(name, words[1:], &issues, &prs)...)
		case "git":
			obs = append(obs, g.action(dir, words[1:], &commits, out)...)
		case edition.CLI():
			obs = append(obs, f10Action(skipFlags(words[1:], "-C", "--project"), stdout, &prs, &commits)...)
		}
	}

	return obs
}

// cdTarget is the directory a `cd` moves to. It is empty when the shell
// would have to expand it, so no fallback guesses the repo.
func cdTarget(dir string, args []string) string {
	args = positional(args)
	if len(args) == 0 || strings.ContainsAny(args[0], "$`~*") || args[0] == "-" {
		return ""
	}

	if filepath.IsAbs(args[0]) {
		return filepath.Clean(args[0])
	}

	if dir == "" {
		return ""
	}

	return filepath.Join(dir, args[0])
}

// f10Action reads the f10 commands that create or read, each by what
// it prints. `pr create` prints the url, and `task create` the new id alone
// on its line. `task read` prints a `# <id>: <title>` line. `commit` records
// its own commit, so its line, passed through, is consumed and not counted.
func f10Action(args []string, stdout string, prs *[]string, commits *[][]string) []Observation {
	switch {
	case len(args) > 1 && args[0] == "project" && args[1] == "load":
		if strings.Contains(stdout, projectLoaded) {
			return []Observation{&StepStarted{Steps: positional(args[2:])}}
		}

		return nil
	case len(args) > 0 && args[0] == "commit":
		committed(commits)

		return nil
	case len(args) > 1 && args[0] == "task" && args[1] == "read":
		if m := readTitle.FindStringSubmatch(stdout); m != nil {
			return []Observation{&TaskRead{ID: m[1]}}
		}

		// a failed read prints nothing on stdout, and help is no read
		if strings.TrimSpace(stdout) == "" || slices.Contains(args, "--help") || slices.Contains(args, "-h") {
			return nil
		}

		typed := append(positional(args[2:]), "")

		return []Observation{&TaskRead{ID: typed[0], Untitled: true}}
	case len(args) < 2 || args[1] != "create":
		return nil
	case args[0] == "pr" && len(*prs) > 0:
		url := (*prs)[0]
		*prs = (*prs)[1:]

		return []Observation{&PRCreated{Host: "f10", URL: url}}
	case args[0] == "task":
		if id := strings.TrimSpace(stdout); id != "" && !strings.ContainsAny(id, " \t\n") {
			return []Observation{&IssueCreated{Host: "f10", ID: id}}
		}
	}

	return nil
}

// committed takes the next commit line git printed, if any.
func committed(commits *[][]string) []Observation {
	if len(*commits) == 0 {
		return nil
	}

	m := (*commits)[0]
	*commits = (*commits)[1:]

	return []Observation{&Committed{
		Branch:  strings.TrimSuffix(m[1], " (root-commit)"),
		SHA:     m[2],
		Subject: m[3],
	}}
}

// hostCreate pairs `gh issue create` and the like with the urls printed, in
// order, so two creates in one call take one url each.
func hostCreate(host string, args []string, issues, prs *[]string) []Observation {
	if len(args) < 2 || args[1] != "create" {
		return nil
	}

	switch {
	case args[0] == "issue" && len(*issues) > 0:
		url := (*issues)[0]
		*issues = (*issues)[1:]

		return []Observation{&IssueCreated{Host: host, URL: url}}
	case (host == "gh" && args[0] == "pr" || host == "glab" && args[0] == "mr") && len(*prs) > 0:
		url := (*prs)[0]
		*prs = (*prs)[1:]

		return []Observation{&PRCreated{Host: host, URL: url}}
	}

	return nil
}

// recentRef bounds how old a reflog entry may be and still be this call's:
// a call that cut its output is read from the repo right after it ran.
const recentRef = 10 * time.Minute

// gitReader reads the repo a git command acted on. A nil run reads nothing.
type gitReader struct {
	run Git
	now time.Time
}

func (g gitReader) action(dir string, args []string, commits *[][]string, out string) []Observation {
	dir, args = gitDir(dir, args)
	if len(args) == 0 {
		return nil
	}

	switch args[0] {
	case "commit":
		if obs := committed(commits); obs != nil {
			return obs
		}

		if slices.Contains(args, "--dry-run") {
			return nil
		}

		return g.head(dir)
	case "push":
		return g.push(dir, args[1:], out)
	}

	return nil
}

// gitDir applies `git -C` to dir and drops git's global flags.
func gitDir(dir string, args []string) (string, []string) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		flag := args[0]
		if !slices.Contains([]string{"-C", "-c", "--git-dir", "--work-tree", "--namespace"}, flag) || len(args) < 2 {
			args = args[1:]

			continue
		}

		if flag == "-C" {
			dir = cdTarget(dir, args[1:2])
		}

		args = args[2:]
	}

	return dir, args
}

func (g gitReader) push(dir string, args []string, out string) []Observation {
	p := &Pushed{}
	if m := pushRemote.FindStringSubmatch(out); m != nil {
		p.Remote = m[1]
	}

	lines := pushedRef.FindAllStringSubmatch(out, -1)
	for _, m := range lines {
		p.Refs = append(p.Refs, m[2])
	}

	remote, src, dst := g.pushTarget(dir, args)

	switch {
	case len(lines) > 0:
		p.SHA = lines[0][1]
		if p.SHA == "" && remote != "" { // a new ref's line carries no sha
			p.SHA = g.git(dir, "rev-parse", "--verify", "-q", "refs/remotes/"+remote+"/"+lines[0][4])
		}

		return []Observation{p}
	case remote == "" || slices.ContainsFunc(args, func(a string) bool {
		return slices.Contains([]string{"-n", "--dry-run", "-d", "--delete", "--all", "--mirror", "--tags"}, a)
	}):
		return nil
	}

	// a quiet push moved the tracking ref to the local branch just now. A
	// fetch or pull moves it too, so its reflog entry must be the push's
	tracking := "refs/remotes/" + remote + "/" + dst

	sha := g.git(dir, "rev-parse", "--verify", "-q", src+"^{commit}")
	if sha == "" || sha != g.git(dir, "rev-parse", "--verify", "-q", tracking) ||
		g.git(dir, "log", "-g", "-1", "--format=%gs", tracking) != "update by push" || !g.recent(dir, tracking) {
		return nil
	}

	p.Refs, p.SHA = []string{src + " -> " + dst}, sha
	if p.Remote == "" {
		p.Remote = g.git(dir, "remote", "get-url", remote)
	}

	return []Observation{p}
}

// pushTarget is the remote, local branch and remote branch a push names,
// else the current branch's upstream. All are empty when neither reads.
func (g gitReader) pushTarget(dir string, args []string) (string, string, string) {
	if g.run == nil || dir == "" {
		return "", "", ""
	}

	var pos []string

	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case slices.Contains([]string{"-o", "--push-option", "--repo", "--receive-pack", "--exec"}, a):
			i++
		case !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		}
	}

	branch := g.git(dir, "rev-parse", "--abbrev-ref", "HEAD")

	if len(pos) < 2 {
		upstream := g.git(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
		remote, dst, ok := strings.Cut(upstream, "/")

		if len(pos) == 1 && pos[0] != remote || !ok {
			if len(pos) == 0 {
				return "", "", ""
			}

			return pos[0], branch, branch
		}

		return remote, branch, dst
	}

	src, dst, ok := strings.Cut(strings.TrimPrefix(pos[1], "+"), ":")
	if src == "HEAD" {
		src = branch
	}

	if !ok || dst == "HEAD" {
		dst = src
	}

	return pos[0], src, strings.TrimPrefix(dst, "refs/heads/")
}

// head is HEAD's commit when HEAD's last reflog entry is a commit made just
// now. A commit that failed leaves an older entry, or one already counted.
func (g gitReader) head(dir string) []Observation {
	entry := g.git(dir, "log", "-g", "-1", "--date=unix", "--format=%gs", "HEAD")
	if !strings.HasPrefix(entry, "commit") || !g.recent(dir, "HEAD") {
		return nil
	}

	sha := g.git(dir, "rev-parse", "--short", "HEAD")
	if sha == "" {
		return nil
	}

	return []Observation{&Committed{
		Branch:  g.git(dir, "rev-parse", "--abbrev-ref", "HEAD"),
		SHA:     sha,
		Subject: g.git(dir, "log", "-1", "--format=%s", "HEAD"),
	}}
}

// recent reports ref's last reflog entry younger than recentRef.
func (g gitReader) recent(dir, ref string) bool {
	selector := g.git(dir, "log", "-g", "-1", "--date=unix", "--format=%gd", ref) // ref@{<unix>}
	_, stamp, ok := strings.Cut(strings.TrimSuffix(selector, "}"), "@{")

	at, err := strconv.ParseInt(stamp, 10, 64)
	if !ok || err != nil {
		return false
	}

	return g.now.Sub(time.Unix(at, 0)) < recentRef
}

func (g gitReader) git(dir string, args ...string) string {
	if g.run == nil || dir == "" {
		return ""
	}

	out, err := g.run(dir, args...)
	if err != nil {
		return ""
	}

	return out
}

// stripPrefix drops what runs a command without being it: env assignments
// and the wrappers `env`, `command`, `exec`, `time`, `nohup`.
func stripPrefix(words []string) []string {
	for len(words) > 0 {
		w := words[0]
		if !envAssign.MatchString(w) && !slices.Contains([]string{"env", "command", "exec", "time", "nohup"}, w) {
			break
		}

		words = words[1:]
	}

	return words
}

// skipFlags drops leading flags, taking a value after each flag named in
// withValue, up to the subcommand.
func skipFlags(args []string, withValue ...string) []string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if slices.Contains(withValue, args[0]) && len(args) > 1 {
			args = args[2:]
		} else {
			args = args[1:]
		}
	}

	return args
}

func positional(args []string) []string {
	out := []string{}

	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			out = append(out, a)
		}
	}

	return out
}

// Segments splits a command line into its simple commands as unquoted words.
// Redirections with their targets, heredoc bodies and comments are dropped,
// `$(...)` stays inside its word. It reads, never evaluates: no expansion.
func Segments(line string) [][]string {
	t := tokenizer{src: []rune(line)}
	t.run()

	return t.segs
}

type tokenizer struct {
	src      []rune
	i        int
	segs     [][]string
	words    []string
	word     strings.Builder
	inWord   bool
	dropNext bool     // the next word is a redirection target
	heredocs []string // delimiters whose bodies start at the next newline
	dashDocs []bool
}

func (t *tokenizer) peek(off int) rune {
	if t.i+off < len(t.src) {
		return t.src[t.i+off]
	}

	return 0
}

func (t *tokenizer) endWord() {
	if !t.inWord {
		return
	}

	if t.dropNext {
		t.dropNext = false
	} else {
		t.words = append(t.words, t.word.String())
	}

	t.word.Reset()
	t.inWord = false
}

func (t *tokenizer) endSeg() {
	t.endWord()

	if len(t.words) > 0 {
		t.segs = append(t.segs, t.words)
	}

	t.words = nil
	t.dropNext = false
}

func (t *tokenizer) add(r rune) {
	t.word.WriteRune(r)
	t.inWord = true
}

func (t *tokenizer) run() {
	for t.i < len(t.src) {
		c := t.src[t.i]

		switch {
		case c == '\\':
			if next := t.peek(1); next == '\n' {
				t.i += 2 // a line continuation joins the lines
			} else {
				if next != 0 {
					t.add(next)
				}

				t.i += 2
			}
		case c == '\'':
			t.quoted('\'')
		case c == '"':
			t.quoted('"')
		case c == '$' && t.peek(1) == '(':
			t.substitution()
		case c == '#' && !t.inWord:
			for t.i < len(t.src) && t.src[t.i] != '\n' {
				t.i++
			}
		case c == '\n':
			t.endSeg()
			t.i++
			t.skipHeredocs()
		case c == ' ' || c == '\t':
			t.endWord()
			t.i++
		case c == ';' || c == '(' || c == ')':
			t.endSeg()
			t.i++
		case c == '&' || c == '|':
			t.endSeg()
			t.i++

			if t.peek(0) == c {
				t.i++
			}
		case c == '<' || c == '>':
			t.redirection(c)
		default:
			t.add(c)
			t.i++
		}
	}

	t.endSeg()
}

// quoted copies a quoted span into the current word. Double quotes keep
// backslash escapes of the characters the shell escapes there.
func (t *tokenizer) quoted(q rune) {
	t.inWord = true
	t.i++

	for t.i < len(t.src) && t.src[t.i] != q {
		c := t.src[t.i]
		if q == '"' && c == '\\' && strings.ContainsRune("\"\\$`", t.peek(1)) {
			c = t.peek(1)
			t.i++
		}

		t.word.WriteRune(c)
		t.i++
	}

	t.i++ // the closing quote
}

// substitution copies `$(...)` whole, nesting included, into the word.
func (t *tokenizer) substitution() {
	depth := 0

	for t.i < len(t.src) {
		c := t.src[t.i]
		t.add(c)
		t.i++

		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

// redirection drops `>`, `2>&1`, `<file` and the like with their target, and
// queues a here-document's delimiter.
func (t *tokenizer) redirection(c rune) {
	// a word of digits right before is the descriptor, not an argument
	if t.inWord && strings.Trim(t.word.String(), "0123456789") == "" {
		t.word.Reset()
		t.inWord = false
	} else {
		t.endWord()
	}

	if c == '<' && t.peek(1) == '<' && t.peek(2) != '<' {
		t.i += 2

		dash := t.peek(0) == '-'
		if dash {
			t.i++
		}

		for t.peek(0) == ' ' || t.peek(0) == '\t' {
			t.i++
		}

		var delim strings.Builder

		for t.i < len(t.src) && !strings.ContainsRune(" \t\n;&|<>()", t.src[t.i]) {
			if r := t.src[t.i]; r != '\'' && r != '"' && r != '\\' {
				delim.WriteRune(r)
			}

			t.i++
		}

		t.heredocs = append(t.heredocs, delim.String())
		t.dashDocs = append(t.dashDocs, dash)

		return
	}

	for t.i < len(t.src) && strings.ContainsRune("<>&|", t.src[t.i]) {
		t.i++
	}

	t.dropNext = true
}

// skipHeredocs skips the bodies queued on the line just ended.
func (t *tokenizer) skipHeredocs() {
	for k, delim := range t.heredocs {
		for t.i < len(t.src) {
			end := t.i
			for end < len(t.src) && t.src[end] != '\n' {
				end++
			}

			line := string(t.src[t.i:end])
			if t.dashDocs[k] {
				line = strings.TrimLeft(line, "\t")
			}

			t.i = min(end+1, len(t.src))

			if line == delim {
				break
			}
		}
	}

	t.heredocs, t.dashDocs = nil, nil
}
