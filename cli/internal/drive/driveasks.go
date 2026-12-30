package drive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/agents"
	"github.com/amberpixels/f10/cli/internal/asknotify"
	"github.com/amberpixels/f10/cli/internal/asks"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/nextaction"
	"github.com/amberpixels/f10/cli/internal/state"
)

// raise puts a task's ask in the inbox, naming this drive, so an answer
// from any way in finds its way back here. askedAt, the run's ask time, tells
// an ask the pane already answered from a new one.
func (in *DriveInput) raise(ctx context.Context, r *DriveRun, skill, text string, askedAt time.Time) {
	if in.InboxDir == "" {
		return
	}

	asknotify.RaiseAsk(ctx, in.Out, in.InboxDir, asks.Ask{
		Task:     r.Task.Ref.ID,
		Root:     in.Root,
		Main:     in.Main,
		Project:  filepath.Base(in.Main),
		Worktree: r.O.Path,
		Suffix:   r.Task.Suffix,
		Drive:    in.number(),
		Skill:    skill,
		Text:     text,
		AskedAt:  askedAt,
	}, in.Now(), in.Notify)
}

// asking reports a question that stopped no phase and is still to be
// settled, a ci triage's or a catchup's. The run keeps an ask until its turn
// reports, so the inbox says whether it is open. The same ask answered there
// is settled, unless its answer still waits in the book.
func (in *DriveInput) asking(r *DriveRun, run *state.Run) bool {
	if run == nil || run.Ask == "" || drivectl.StoppedRun(run) {
		return false
	}

	if a, ok := in.Answers.Keyed(r.Task.Ref.ID); ok && a.Skill != "finish" {
		return true
	}

	if in.InboxDir == "" {
		return true
	}

	a, open, err := asks.Get(in.InboxDir, asks.Key(in.Root, r.Task.Ref.ID))

	// no record yet is an ask nobody raised, and another ask's record is older
	return err != nil || open || !a.AskedAt.Equal(run.AskAt)
}

// takeInbox: an answer the agent already heard makes the next send follow
// that turn; any other joins the answers as an --answer would. The inbox's
// answer came first, so an --answer for the same task goes unused.
func (in *DriveInput) takeInbox(tasks []DriveTask) {
	if in.InboxDir == "" || in.Root == "" {
		return
	}

	untaken, err := asks.Untaken(in.InboxDir, in.Root)
	if err != nil {
		fmt.Fprintf(in.Out, "  reading the inbox: %v\n", err)
	}

	for _, a := range untaken {
		i := slices.IndexFunc(tasks, func(t DriveTask) bool { return strings.EqualFold(t.Ref.ID, a.Task) })
		if i < 0 {
			continue
		}

		id := tasks[i].Ref.ID

		if given, ok := in.Answers.Keyed(id); ok && given.Text != a.Answer {
			in.inboxNotes = append(in.inboxNotes, fmt.Sprintf("--answer for %s went unused: %s answered it %s at %s",
				id, id, asks.Way(a.By), a.AnsweredAt.Local().Format("15:04")))
		}

		from := heardInbox
		if a.DeliveredAt.IsZero() || a.Skill == "finish" {
			from = fromInbox
		}

		in.Answers.Give(answer{
			Task: id, Text: a.Answer, From: from, At: a.AnsweredAt, Skill: a.Skill, AskedAt: a.AskedAt, Ask: a.Text,
		})

		in.taken(a.Key())
	}
}

func (in *DriveInput) taken(key string) {
	if err := asks.Update(in.InboxDir, key, func(a *asks.Ask) { a.TakenAt = in.Now() }); err != nil {
		fmt.Fprintf(in.Out, "  marking %s's answer taken: %v\n", key, err)
	}
}

// delivered records that the inbox answer a reached its agent, or finish. An
// --answer names no ask, and claimSent marks the one it closes itself.
func (in *DriveInput) delivered(id string, a answer) {
	if in.InboxDir == "" || a.AskedAt.IsZero() {
		return
	}

	err := asks.MarkDelivered(in.InboxDir, asks.Key(in.Root, id), a.AskedAt, in.Now())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(in.Out, "  marking %s's answer delivered: %v\n", in.id(id), err)
	}
}

// claimSent closes the task's open ask with the answer this drive sends, so
// every other way in shows it answered.
func (in *DriveInput) claimSent(ctx context.Context, r *DriveRun, answer string) {
	if in.InboxDir == "" {
		return
	}

	key := asks.Key(in.Root, r.Task.Ref.ID)
	if a, err := asks.Claim(in.InboxDir, key, asks.ByDrive, answer, true, in.Now()); err == nil {
		in.taken(key)
		agents.ReleasePane(ctx, in.Out, a)
	}
}

// resumeAnswered reports an ask answered after this drive last looked, for
// which the drive must run again: the answer's claimer saw the drive's lease
// held and left it here. Outside the daemon it names the command instead.
func (in *DriveInput) resumeAnswered(tasks []DriveTask) bool {
	if in.Rec == nil || in.InboxDir == "" || in.Draining.Load() || in.Rec.Cancelled != nil {
		return false
	}

	untaken, _ := asks.Untaken(in.InboxDir, in.Root)

	for _, a := range untaken {
		if !slices.ContainsFunc(tasks, func(t DriveTask) bool { return strings.EqualFold(t.Ref.ID, a.Task) }) {
			continue
		}

		if !in.DaemonRun {
			fmt.Fprintf(
				in.Out,
				"%s was answered %s as this batch stopped: %s takes the answer\n",
				a.Task,
				asks.Way(a.By),
				nextaction.Resume.For(edition.Process(), a.Task),
			)

			return false
		}

		fmt.Fprintf(in.Out, "%s was answered %s as this batch stopped: batch %d resumes for it\n",
			a.Task, asks.Way(a.By), in.Rec.Number)

		return true
	}

	return false
}

// CloseDriveAsks closes drive n's open asks: a cancelled drive leaves
// nothing waiting in the inbox.
func CloseDriveAsks(ctx context.Context, w io.Writer, dir, root string, n int, now time.Time) {
	open, _ := asks.OpenIn(dir, root)

	for _, a := range open {
		if a.Drive != n {
			continue
		}

		if closed, err := asks.Claim(dir, a.Key(), asks.ByCancelled, "", false, now); err == nil {
			_ = asks.Update(dir, a.Key(), func(x *asks.Ask) { x.TakenAt = now })
			agents.ReleasePane(ctx, w, closed)
		}
	}
}

func (in *DriveInput) takeAnswers(tasks []DriveTask) error {
	in.Answers = NewAnswerBook()

	for _, a := range in.Args.Answers {
		if id, text, ok := keyedAnswer(a, tasks); ok {
			in.Answers.Give(answer{Task: id, Text: text, From: fromFlag})

			continue
		}

		if in.Answers.Bare != "" {
			return errors.New("several --answer values name no task: key each one, --answer GH-1=\"1. …\"")
		}

		in.Answers.Give(answer{Text: a, From: fromFlag})
	}

	in.restoreAsks()

	return nil
}

// restoreAsks makes a kept answer the inbox answer it was before the drive
// stopped, since the record's answers come back as --answer values.
func (in *DriveInput) restoreAsks() {
	if in.Rec == nil {
		return
	}

	for _, id := range in.keptAnswers {
		ask, inbox := in.Rec.AnswerAsks[id]
		if a, ok := in.Answers.Keyed(id); ok && inbox && a.From == fromFlag {
			a.From, a.Skill, a.AskedAt, a.Ask = fromInbox, ask.Skill, ask.AskedAt, ask.Text
			in.Answers.Give(a)
		}
	}
}

// keyedAnswer splits an --answer that names one of the drive's tasks into
// its id and text; any other answer is bare, an "=" in its text included.
func keyedAnswer(a string, tasks []DriveTask) (string, string, bool) {
	key, text, ok := strings.Cut(a, "=")
	if !ok {
		return "", "", false
	}

	i := slices.IndexFunc(tasks, func(t DriveTask) bool { return strings.EqualFold(t.Ref.ID, strings.TrimSpace(key)) })
	if i < 0 {
		return "", "", false
	}

	return tasks[i].Ref.ID, strings.TrimSpace(text), true
}

func answerFlags(asking []string) string {
	if len(asking) == 1 {
		return ` --answer "1. … 2. …"`
	}

	var b strings.Builder
	for _, id := range asking {
		b.WriteString(` --answer "` + id + `=1. … 2. …"`)
	}

	return b.String()
}

// finishAnswer takes a bare answer only when it is merge or local, and a
// keyed one only when it answers finish's own question, so one meant for an
// agent's question stays there.
func (in *DriveInput) finishAnswer(r *DriveRun) (string, error) {
	id := r.Task.Ref.ID

	if a, ok := in.Answers.Keyed(id); ok && !in.agentsAnswer(r, a) {
		in.Answers.takeKeyed(id)
		in.took(id, "finish", a.Text)
		in.delivered(id, a)

		if c := finishChoice(a.Text); c != "" {
			return c, nil
		}

		return "", fmt.Errorf("the answer to finish is %q: answer %s or %s", a.Text, finishLeaveOpen, finishMerge)
	}

	if c := finishChoice(in.Answers.Bare); c != "" {
		in.Answers.Bare = ""
		in.took(id, "finish", c)

		return c, nil
	}

	return "", nil
}

// agentsAnswer reports a keyed answer that is not finish's. The drive raises
// finish's question under its own skill, so an inbox answer without it was
// never finish's. An --answer names no step: it is the agent's while the run asks.
func (in *DriveInput) agentsAnswer(r *DriveRun, a answer) bool {
	switch {
	case a.Skill == "finish":
		return false
	case a.Skill != "" || a.From != fromFlag:
		return true
	case r.O.Path == "":
		return false
	}

	run, _ := in.run(r.O.Path)

	return run != nil && run.Ask != ""
}

// wanted reports an agent's answer its run still waits for. An inbox answer
// must answer the run's own ask: the time or the text matches, since an ask
// raised again keeps its first time in the inbox. An --answer names no ask.
func wanted(a answer, run *state.Run) bool {
	if run == nil || (run.Ask == "" && !drivectl.StoppedRun(run)) {
		return false
	}

	if a.AskedAt.IsZero() && a.Ask == "" {
		return true
	}

	return run.Ask != "" && (a.AskedAt.Equal(run.AskAt) || a.Ask == run.Ask)
}

// dropUsed takes an agent's answer whose question is settled out of the
// book, and records where it went.
func (in *DriveInput) dropUsed(r *DriveRun, a answer) {
	id := r.Task.Ref.ID

	in.Answers.takeKeyed(id)
	in.took(id, a.Skill, a.Text)
	fmt.Fprintf(in.Out, "%s: the answer to the agent's question was already used, dropping it\n", in.id(id))
}

func finishChoice(answer string) string {
	a := strings.ToLower(strings.TrimSpace(answer))
	a = strings.TrimSpace(strings.TrimPrefix(a, "1."))

	if a == finishMerge || a == finishLeaveOpen {
		return a
	}

	return ""
}

func (in *DriveInput) takeAnswer(id string) string { return in.Answers.Take(id) }
