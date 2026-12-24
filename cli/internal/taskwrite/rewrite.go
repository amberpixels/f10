package taskwrite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/callout"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// A Rewrite is a task's new text, composed and not yet written.
type Rewrite struct {
	Body string // the whole new text

	was      string // the task's text it was composed from
	replaced string // the part of was that Body leaves out
	t        *target.Target
	r        ref.Ref
}

// PrepareRewrite composes r's new text: its original request in a callout,
// settled below it, and the lines that link the task to others last. A task
// rewritten before keeps the first original.
func PrepareRewrite(
	ctx context.Context, t *target.Target, r ref.Ref, settled string, warn io.Writer,
) (Rewrite, error) {
	now, err := tasksource.TasksFor(t).Body(ctx, r)
	if err != nil {
		return Rewrite{}, err
	}

	if settled = strings.TrimSpace(settled); settled == "" {
		return Rewrite{}, errors.New("task rewrite reads the new text as markdown on stdin, and it was empty")
	}

	if !now.Local {
		if err := RefuseTransient(t, "the new text", settled); err != nil {
			return Rewrite{}, err
		}
	}

	if now.Plain && slices.Contains(strings.Split(settled, "\n"), tasksource.CommentsHead) {
		return Rewrite{}, fmt.Errorf("a %q line starts a task file's comments, so the new text cannot hold one",
			tasksource.CommentsHead)
	}

	parts, held, err := callout.Split(now.Text)
	if err != nil {
		return Rewrite{}, fmt.Errorf("%s: %w; mend it in the tracker first, nothing was written", r.ID, err)
	}

	original, replaced := now.Text, ""
	if held {
		original, replaced = parts.Original, parts.Rest
	}

	keys := []string{"After"}
	if now.Plain {
		keys = append(keys, "Parent") // a host keeps the parent as a link of its own
	}

	var links []string

	for _, key := range keys {
		line, text, err := keepLink(now.Text, settled, key)
		if err != nil {
			return Rewrite{}, err
		}

		settled = text

		if line != "" {
			links = append(links, line)
		}
	}

	settled = LinkMentions(ctx, t, settled, warn)

	body, err := callout.Compose(original, strings.Join(append([]string{settled}, links...), "\n\n"), now.Plain)
	if err != nil {
		return Rewrite{}, fmt.Errorf("%s: %w; nothing was written", r.ID, err)
	}

	return Rewrite{Body: body + "\n", was: now.Text, replaced: replaced, t: t, r: r}, nil
}

// keepLink is the `<key>: <id>` line the task has now, and settled without
// its own copy of it. A settled text naming another task is refused, since
// a rewrite must not reorder work unnoticed.
func keepLink(now, settled, key string) (string, string, error) {
	line := ""

	for _, l := range callout.Outside(now) {
		if hostops.KeyID(l, key) != "" {
			line = strings.TrimRight(l, " \t\r")

			break
		}
	}

	for id := hostops.KeyIn(settled, key); id != ""; id = hostops.KeyIn(settled, key) {
		if !strings.EqualFold(id, hostops.KeyID(line, key)) {
			return "", "", ui.Refuse(
				ui.ExitUsage,
				fmt.Sprintf(
					"leave the line out, and set it with `%s task update --%s %s`",
					edition.CLI(),
					strings.ToLower(key),
					id,
				),
				"the new text says %s: %s, which is not what the task says now; nothing was written",
				key,
				id,
			)
		}

		settled = hostops.WithKey(settled, key, "")
	}

	return line, strings.TrimSpace(settled), nil
}

// Token stands for the text a preview showed and the task it was made from.
func (rw Rewrite) Token() string { return digest(rw.was) + "-" + digest(rw.Body) }

// Write writes the text when token is the one its preview printed.
func (rw Rewrite) Write(ctx context.Context, token string) error {
	const again = "; nothing was written, preview it again and have that approved"

	was, body, _ := strings.Cut(token, "-")

	switch {
	case was != digest(rw.was):
		return fmt.Errorf("%s: %w"+again, rw.r.ID, tasksource.ErrBodyChanged)
	case body != digest(rw.Body):
		return fmt.Errorf("%s: this is not the text the preview showed"+again, rw.r.ID)
	}

	err := tasksource.TasksFor(rw.t).SetBody(ctx, rw.r, rw.was, rw.Body)
	if errors.Is(err, tasksource.ErrBodyChanged) {
		return fmt.Errorf("%s: %w"+again, rw.r.ID, err)
	}

	return err
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:6])
}

var (
	linkRE = regexp.MustCompile(`\]\(\s*<?([^\s)>]+)|(https?://[^\s)>"'\]]+)`)
	taskRE = regexp.MustCompile(`(?m)^\s*(?:[-*+]|\d+[.)])\s+\[[ xX]\]\s+(.+?)\s*$`)
)

// Dropped is what an earlier rewrite's text holds and the new one lacks:
// link and image addresses, and checklist items. The callout keeps only the
// first original, so nothing else on the task still has them.
func (rw Rewrite) Dropped() []string {
	var out []string

	add := func(found string) {
		if found != "" && !strings.Contains(rw.Body, found) && !slices.Contains(out, found) {
			out = append(out, found)
		}
	}

	for _, m := range linkRE.FindAllStringSubmatch(rw.replaced, -1) {
		add(m[1] + m[2])
	}

	for _, m := range taskRE.FindAllStringSubmatch(rw.replaced, -1) {
		add(m[1])
	}

	return out
}
