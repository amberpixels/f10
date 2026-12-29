package pr

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/prpart"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/reviews"
	"github.com/amberpixels/f10/cli/internal/stack"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskstatus"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
	"github.com/amberpixels/f10/cli/internal/taskwrite"
	"github.com/amberpixels/f10/cli/internal/textx"
	"github.com/amberpixels/f10/cli/internal/trace"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// statusLimit is the longest description a commit status takes.
const statusLimit = 140

// openPull is the subject's open request, read whole, for a command that
// writes to it: a merged or closed one, or none, is refused by name.
func openPull(ctx context.Context, cmd *cli.Command) (hostops.Host, forge.PR, error) {
	h, p, _, _, err := openPullOf(ctx, cmd)

	return h, p, err
}

// openPullOf is openPull with the task the request ships, nil for none, and
// the target, whose tracker.title the title is written through.
func openPullOf(
	ctx context.Context,
	cmd *cli.Command,
) (hostops.Host, forge.PR, *ref.Ref, *target.Target, error) {
	t, err := target.For(ctx, cmd)
	if err != nil {
		return hostops.Host{}, forge.PR{}, nil, nil, err
	}

	s, err := reviews.ResolvePRSubject(ctx, t, cmd.Args().First())
	if err != nil {
		return hostops.Host{}, forge.PR{}, nil, nil, err
	}

	if s.LookupErr != nil {
		return hostops.Host{}, forge.PR{}, nil, nil, s.LookupErr
	}

	if s.Number == 0 {
		return hostops.Host{}, forge.PR{}, nil, nil, fmt.Errorf("no open PR for %s", s.Branch)
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return hostops.Host{}, forge.PR{}, nil, nil, err
	}

	p, err := h.PR(ctx, strconv.Itoa(s.Number))
	if err != nil {
		return hostops.Host{}, forge.PR{}, nil, nil, err
	}

	if err := RequireOpen(p); err != nil {
		return hostops.Host{}, forge.PR{}, nil, nil, err
	}

	return h, p, s.Task, t, nil
}

// PullTitle is the title a request opens or is retitled with. It carries the
// lead's id through tracker.title whatever the draft said. A bundle's names
// its riders after that id.
func PullTitle(title string, task *ref.Ref, titles tasktitle.Template) string {
	// a transient's id never reaches a title: the draft stands as written
	if title == "" || task == nil || task.Head().Transient() {
		return title
	}

	// with no tracker.title, the form a bundle's title already takes
	if titles == "" {
		titles = "{id}: {title}"
	}

	lead := task.Head()
	bundled := len(lead.Riders()) > 0

	// the riders tag hangs on the id, so a bundle under a template without
	// {id} takes BundleTitle's own `<id> (+riders): ` form instead
	if bundled && !strings.Contains(string(titles), "{id}") {
		return ref.BundleTitle(title, *task)
	}

	bare := ref.WithoutRiders(title, lead.ID)
	if !ref.LeadsWith(bare, lead.ID) && !titles.Applied(bare, lead.ID, lead.Number) {
		title = titles.Render(lead.ID, lead.Number, bare)
	}

	return ref.BundleTitle(title, *task)
}

func RequireOpen(p forge.PR) error {
	if p.Status != forge.Open {
		return fmt.Errorf("%s is %s: nothing written", p.URL, p.Status)
	}

	return nil
}

func runPREdit(ctx context.Context, cmd *cli.Command) error {
	title, file := cmd.String("title"), cmd.String("body-file")
	if title == "" && file == "" {
		return ui.Refuse(ui.ExitUsage, "pass --title, --body-file, or both", "pr edit needs something to change")
	}

	if cmd.Bool("over-edits") && cmd.Bool("patch") {
		return ui.Refuse(ui.ExitUsage, "pass one of --over-edits and --patch",
			"--over-edits replaces a person's edits and --patch keeps them")
	}

	var body string

	if file != "" {
		var err error
		if body, err = readBody(cmd, file); err != nil {
			return err
		}
	}

	h, p, task, t, err := openPullOf(ctx, cmd)
	if err != nil {
		return err
	}

	if err := taskwrite.RefuseTransient(t, "the PR text", title, body); err != nil {
		return err
	}

	if body != "" {
		body = taskwrite.LinkMentions(ctx, t, body, cmd.ErrWriter)
	}

	title = PullTitle(title, task, t.Effective.TitleTemplate)

	// a body drafted again carries the closing keyword again: a request
	// declared a part keeps its task open, so the keyword is turned here
	if task != nil && t.HostCloses() {
		body = prpart.Redraft(p, body, task.Head().Number)
	}

	body, err = StampedBody(p, title, body, cmd.Bool("over-edits"), cmd.Bool("patch"))
	if err != nil {
		return err
	}

	return h.EditPull(ctx, strconv.Itoa(p.Number), title, body)
}

// runPRPart declares the open request a part of its task, or takes that
// back. A merged one is refused, because the rule reads what was declared
// before the merge.
func runPRPart(ctx context.Context, cmd *cli.Command) error {
	undo, left := cmd.Bool("undo"), cmd.String("left")
	if undo && left != "" {
		return ui.Refuse(
			ui.ExitUsage,
			"pass one of --undo and --left",
			"--undo takes the declaration and its line back",
		)
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	if err := taskwrite.RefuseTransient(t, "the PR text", "", left); err != nil {
		return err
	}

	p, err := reviews.DeclarePart(ctx, t, cmd.Args().First(), !undo, left)
	if errors.Is(err, prpart.ErrNoPlace) {
		return ui.Refuse(ui.ExitDeclined, "turn traces on, or write `Part of #<n>` in the description by hand",
			"%s: %v", p.URL, err)
	}

	if err != nil {
		return err
	}

	if undo {
		fmt.Fprintf(cmd.Writer, "%s: the merge finishes its task again\n", p.URL)

		return nil
	}

	fmt.Fprintf(cmd.Writer, "%s: declared a part, so its task stays open after the merge\n", p.URL)

	return nil
}

// StampedBody takes the block's checksum from the final title and body, since
// the id and the links were added after the step drafted them. Text a person
// changed is refused unless over says they agreed. patch says the draft still
// holds their edits, so it is written and keeps reading as edited.
func StampedBody(p forge.PR, title, body string, over, patch bool) (string, error) {
	held, ok := trace.ParseState(p.Body)
	if ok && held.Edited(p.Title, p.Body) && !over && !patch {
		return "", ui.Refuse(
			ui.ExitDeclined,
			"ask before rewriting it, then pass --over-edits; a draft that is the current body with lines added passes --patch",
			"%s: its title or body was changed by hand since it was last written, so nothing is written",
			p.URL,
		)
	}

	newTitle, newBody := cmp.Or(title, p.Title), cmp.Or(body, p.Body)

	var (
		out string
		err error
	)

	if over {
		out, err = trace.StampText(newTitle, newBody)
	} else {
		out, err = trace.Restamp(p.Title, p.Body, newTitle, newBody)
	}

	if err != nil {
		return "", err
	}

	// a title alone sends the body only when its checksum moved with it
	if body == "" && out == p.Body {
		return "", nil
	}

	return out, nil
}

// readBody reads a PR body from file, - meaning stdin; an empty one is
// refused, since it would blank the description.
func readBody(cmd *cli.Command, file string) (string, error) {
	var (
		in  []byte
		err error
	)

	if file == "-" {
		in, err = io.ReadAll(cmd.Reader)
	} else {
		in, err = os.ReadFile(filepath.Clean(file))
	}

	if err != nil {
		return "", fmt.Errorf("reading the body: %w", err)
	}

	body := strings.TrimSpace(string(in))
	if body == "" {
		return "", fmt.Errorf("the body in %s is empty", file)
	}

	return body, nil
}

// runPRCreate opens the branch checked out here against the base pr base
// prints, so the two never disagree. An open request is printed instead, so
// a retried step never opens two.
func runPRCreate(ctx context.Context, cmd *cli.Command) error {
	body, err := readBody(cmd, cmd.String("body-file"))
	if err != nil {
		return err
	}

	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	if err := taskwrite.RefuseTransient(t, "the PR text", cmd.String("title"), body); err != nil {
		return err
	}

	syncBundle(ctx, cmd, t)

	s, err := reviews.ResolvePRSubject(ctx, t, "")
	if err != nil {
		return err
	}

	if s.LookupErr != nil {
		return fmt.Errorf("could not tell whether %s has an open PR: %w", s.Branch, s.LookupErr)
	}

	if s.Number > 0 {
		h, err := hostops.HostOf(t)
		if err != nil {
			return err
		}

		p, err := h.PR(ctx, strconv.Itoa(s.Number))
		if err != nil {
			return err
		}

		ui.Warnf(cmd.ErrWriter, "already open for %s, nothing created", s.Branch)
		_, err = fmt.Fprintln(cmd.Writer, p.URL)

		return err
	}

	base, err := s.Base(ctx, cmd.ErrWriter)
	if err != nil {
		return err
	}

	if stack.RefSHA(ctx, s.Main, "refs/remotes/origin/"+base) == "" {
		return fmt.Errorf("the base %s is not on origin: push it first", base)
	}

	if head := stack.RefSHA(
		ctx,
		t.Layout.CheckoutRoot,
		"HEAD",
	); stack.RefSHA(
		ctx,
		s.Main,
		"refs/remotes/origin/"+s.Branch,
	) != head {
		return fmt.Errorf("origin does not have %s at HEAD: run `git push -u origin %s` first", s.Branch, s.Branch)
	}

	h, err := hostops.HostOf(t)
	if err != nil {
		return err
	}

	url, err := h.OpenPull(ctx, forge.NewPull{
		Head: s.Branch, Base: base, Body: taskwrite.LinkMentions(ctx, t, body, cmd.ErrWriter),
		Title:  PullTitle(cmd.String("title"), s.Task, t.Effective.TitleTemplate),
		Labels: cmd.StringSlice("label"), Assignees: cmd.StringSlice("assignee"), Draft: cmd.Bool("draft"),
	})
	if err != nil {
		return err
	}

	// the PR exists by now, so a status that failed to move is a warning. A
	// draft is not up for review, so shipped waits for a PR that is
	if s.Task != nil && !cmd.Bool("draft") {
		for _, note := range taskstatus.For(t).MoveShipped(ctx, *s.Task) {
			ui.Warnf(cmd.ErrWriter, "%s", note)
		}
	}

	if _, err := fmt.Fprintln(cmd.Writer, url); err != nil {
		return err
	}

	if s.Task != nil {
		nextaction.Print(cmd.ErrWriter, edition.Process(), "pr create", s.Task.ID, t.Layout.StorageRoot.Path())
	}

	return nil
}

func runPRComment(ctx context.Context, cmd *cli.Command) error {
	in, err := io.ReadAll(cmd.Reader)
	if err != nil {
		return fmt.Errorf("reading the comment from stdin: %w", err)
	}

	body := strings.TrimSpace(string(in))
	if body == "" {
		return errors.New("pr comment reads the comment as markdown on stdin, and it was empty")
	}

	h, p, _, t, err := openPullOf(ctx, cmd)
	if err != nil {
		return err
	}

	if err := taskwrite.RefuseTransient(t, "the comment", body); err != nil {
		return err
	}

	link := func(text string) string { return taskwrite.LinkMentions(ctx, t, text, cmd.ErrWriter) }

	url, err := LinkedCommentOnce(ctx, cmd.ErrWriter, h, p, link, cmd.String("reply-to"), cmd.String("quote"), body)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, url)

	return err
}

// LinkedCommentOnce links the body before CommentOnce compares it, so a
// retry finds the linked text it posted instead of posting it again.
func LinkedCommentOnce(
	ctx context.Context,
	warn io.Writer,
	h hostops.Host,
	p forge.PR,
	link func(string) string,
	replyTo, quote, body string,
) (string, error) {
	return CommentOnce(ctx, warn, h, p, replyTo, quote, link(body))
}

// CommentOnce never posts the same text twice where it lands: a retry after
// a post whose answer was lost finds it and returns its url instead. quote
// heads a reply that fell back to the top level, which no thread places.
func CommentOnce(
	ctx context.Context,
	warn io.Writer,
	h hostops.Host,
	p forge.PR,
	replyTo, quote, body string,
) (string, error) {
	number, _ := strconv.Atoi(strconv.Itoa(p.Number))

	var thread string

	if replyTo != "" {
		var err error

		thread, err = h.Thread(ctx, number, replyTo)

		switch {
		case errors.Is(err, forge.ErrNoThread):
			ui.Warnf(warn, "%s names no thread: commenting at the top level", replyTo)

			if quote != "" {
				body = "> " + quote + "\n\n" + body
			}
		case err != nil:
			return "", err
		}
	}

	login, err := h.Login(ctx)
	if err != nil {
		return "", err
	}

	posted, err := h.ThreadComments(ctx, number, p.URL, thread)
	if err != nil {
		return "", err
	}

	for _, c := range posted {
		if strings.EqualFold(c.Author, login) && strings.TrimSpace(c.Body) == body {
			ui.Warnf(warn, "already posted")

			return c.URL, nil
		}
	}

	return h.PostComment(ctx, number, p.URL, thread, body)
}

func runPRStatus(ctx context.Context, cmd *cli.Command) error {
	state := cmd.String("state")
	if state != "success" && state != "failure" {
		return fmt.Errorf("--state is success or failure, not %q", state)
	}

	// a status is a trace, so the switch holds here even when a caller's
	// instructions forget it; checked before any host call
	t, err := target.For(ctx, cmd)
	if err != nil {
		return err
	}

	if !t.Effective.Traces {
		return ui.Refuse(ui.ExitDeclined, "set traces: on in the project's frontmatter to leave commit statuses",
			"a commit status is a trace, and traces are off here")
	}

	h, p, err := openPull(ctx, cmd)
	if err != nil {
		return err
	}

	s := forge.CommitStatus{
		Name:        cmd.String("name"),
		State:       state,
		Description: textx.Cut(strings.TrimSpace(cmd.String("description")), statusLimit),
	}

	line, err := StatusOnce(ctx, cmd.ErrWriter, h, p, cmd.String("sha"), s)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.Writer, line)

	return err
}

// StatusOnce sets the status on the head only, so it never lands on a commit
// the PR has moved past; sha, when given, is the head the caller judged. One
// already set the same way is left alone, so a retry never posts twice.
func StatusOnce(
	ctx context.Context,
	warn io.Writer,
	h hostops.Host,
	p forge.PR,
	sha string,
	s forge.CommitStatus,
) (string, error) {
	head := p.HeadSHA
	if head == "" {
		return "", fmt.Errorf("%s returned no head sha for %s", h.Name, p.URL)
	}

	if sha != "" && !strings.HasPrefix(head, sha) {
		// the host moves a PR's head a moment after a push lands, so a sha
		// built on the head it reports is that push, not a stale commit
		full, err := gitx.Exec(ctx, h.Dir, "rev-parse", "--verify", sha+"^{commit}")
		if err != nil {
			return "", fmt.Errorf("head is %s, not %s: no status set", gitx.ShortSHA(head), sha)
		}

		if ahead, err := gitx.IsAncestor(ctx, h.Dir, head, full); err != nil || !ahead {
			return "", fmt.Errorf("head is %s, not %s: no status set", gitx.ShortSHA(head), sha)
		}

		head = full
	}

	line := fmt.Sprintf("%s %s %s", gitx.ShortSHA(head), s.Name, s.State)

	prev, err := h.LatestStatus(ctx, head, s.Name)
	if err != nil {
		return "", err
	}

	if prev != nil && prev.State == s.State && prev.Description == s.Description {
		ui.Warnf(warn, "already set")

		return line, nil
	}

	return line, h.SetStatus(ctx, head, s)
}

// MineLine says whether the signed-in user opened p. A failed login read or
// a request with no author is unknown, never no, so a step guarding someone
// else's PR stops on it; the view itself goes on, since explain and demo need
// none of it.
func MineLine(ctx context.Context, warn io.Writer, h hostops.Host, p forge.PR) string {
	owner, err := h.Owner(ctx, p)
	if err != nil {
		ui.Warnf(warn, "who is signed in is unknown: %v", err)
	}

	switch owner {
	case forge.OwnerMine:
		return "mine: yes\n"
	case forge.OwnerOther:
		return "mine: no\n"
	default:
		return "mine: unknown\n"
	}
}
