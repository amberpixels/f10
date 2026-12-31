package tasksource

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/gitx"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// ErrUnconfirmed is an assignee that was sent, with no word that the
// tracker kept it.
var ErrUnconfirmed = errors.New("not confirmed")

// assigner is a source that can say who its caller is and give a task to
// someone in a write of its own.
type assigner interface {
	// Me is the tracker's name for whoever its calls go out as.
	Me(ctx context.Context) (string, error)
	// Assign gives r to name, and fails unless the tracker kept it.
	Assign(ctx context.Context, r ref.Ref, name string) error
}

// Me is the tracker's name for whoever a create of t's project goes out as.
func Me(ctx context.Context, t *target.Target) (string, error) {
	a, ok := TrackerFor(t).(assigner)
	if !ok {
		return "", errors.New("nothing here reaches the tracker to ask who you are")
	}

	return a.Me(ctx)
}

// Assign gives the tracker task r to name. ErrUnconfirmed means it was sent
// and may have been dropped.
func Assign(ctx context.Context, t *target.Target, r ref.Ref, name string) error {
	a, ok := TrackerFor(t).(assigner)
	if !ok {
		return errors.New("nothing here reaches the tracker to assign it")
	}

	return a.Assign(ctx, r, name)
}

func (s FallbackSource) Me(ctx context.Context) (string, error) {
	name, err := s.first.Me(ctx)
	if !declined(err) {
		return name, err
	}

	if rest, ok := s.Rest.(assigner); ok {
		return rest.Me(ctx)
	}

	return "", fmt.Errorf("the driver does not say who \"me\" is (it has no `%s` verb)", trackerdriver.VerbMe)
}

func (s FallbackSource) Assign(ctx context.Context, r ref.Ref, name string) error {
	err := s.first.Assign(ctx, r, name)
	if !declined(err) {
		return err
	}

	if rest, ok := s.Rest.(assigner); ok {
		return rest.Assign(ctx, r, name)
	}

	return fmt.Errorf("the driver declines `%s`", trackerdriver.VerbUpdate)
}

func (s driverSource) Me(ctx context.Context) (string, error) {
	out, err := s.d.Run(ctx, trackerdriver.VerbMe)
	if err != nil {
		return "", err
	}

	name := strings.TrimSpace(out)
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return "", fmt.Errorf("driver %s printed %q, not one name", trackerdriver.VerbMe, out)
	}

	return name, nil
}

// Assign reads any warning as a drop: the contract has a driver drop a
// property its tracker lacks and still exit 0.
func (s driverSource) Assign(ctx context.Context, r ref.Ref, name string) error {
	args := append([]string{r.Number}, hostops.Props{Assignee: name}.Args()...)

	_, warn, err := s.d.RunInput(ctx, "", trackerdriver.VerbUpdate, args...)
	if err != nil {
		return err
	}

	if warn = strings.TrimSpace(warn); warn != "" {
		return fmt.Errorf("%w: %s", ErrUnconfirmed, warn)
	}

	return nil
}

func (s HostSource) Me(ctx context.Context) (string, error) { return s.h.Login(ctx) }

// Assign reads the issue back, because a host may accept someone with no
// access to the project and keep no assignee.
func (s HostSource) Assign(ctx context.Context, r ref.Ref, name string) error {
	if err := s.h.EditIssue(ctx, r.Number, forge.IssueEdit{Assignee: name}); err != nil {
		return err
	}

	iss, err := s.h.Issue(ctx, r.Number)
	if err != nil {
		return fmt.Errorf("%w: reading the issue back failed: %w", ErrUnconfirmed, err)
	}

	if !slices.ContainsFunc(iss.Assignees, func(a string) bool { return forge.SameLogin(name, a) }) {
		return fmt.Errorf("the host did not keep %s as its assignee", name)
	}

	return nil
}

// Me is git's email: nobody signs in to a directory of files, and the board
// knows its reader by that email.
func (s FilesSource) Me(ctx context.Context) (string, error) {
	email, err := gitx.Config(ctx, s.t.Dir, "user.email")
	if err != nil {
		return "", err
	}

	if email = strings.TrimSpace(email); email == "" {
		return "", errors.New("git has no user.email here to name you by")
	}

	return email, nil
}

func (s FilesSource) Assign(ctx context.Context, r ref.Ref, name string) error {
	return s.Update(ctx, nil, r, hostops.Props{Assignee: name})
}
