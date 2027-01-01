package tasksource

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/amberpixels/f10/cli/internal/ref"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/trackerdriver"
)

// sizer is a source whose tracker can hold a task's size.
type sizer interface {
	// SetSize writes the size alone, and fails unless the tracker took it.
	SetSize(ctx context.Context, r ref.Ref, size string) error
}

// SetSize writes r's size to its tracker, or to its file for a transient
// task. Any error means the tracker does not hold it, and that nothing else
// of the task changed.
func SetSize(ctx context.Context, t *target.Target, r ref.Ref, size string) error {
	src := TasksFor(t)
	if routed, ok := src.(RoutedSource); ok {
		src, r = routed.route(r)
	}

	return setSize(ctx, src, r, size)
}

func setSize(ctx context.Context, src taskSource, r ref.Ref, size string) error {
	s, ok := src.(sizer)
	if !ok {
		return errors.New("nothing here writes to the tracker")
	}

	return s.SetSize(ctx, r, size)
}

func (s FallbackSource) SetSize(ctx context.Context, r ref.Ref, size string) error {
	err := s.first.SetSize(ctx, r, size)
	if !declined(err) {
		return err
	}

	if _, ok := s.Rest.(sizer); ok {
		return setSize(ctx, s.Rest, r, size)
	}

	return fmt.Errorf("the driver declines `%s`", trackerdriver.VerbUpdate)
}

// SetSize reads any warning as a drop, as Assign does: the contract has a
// driver drop a flag it does not know and still exit 0.
func (s driverSource) SetSize(ctx context.Context, r ref.Ref, size string) error {
	_, warn, err := s.d.RunInput(ctx, "", trackerdriver.VerbUpdate, r.Number, "--size", size)
	if err != nil {
		return err
	}

	if warn = strings.TrimSpace(warn); warn != "" {
		return errors.New(warn)
	}

	return nil
}

func (s HostSource) SetSize(ctx context.Context, r ref.Ref, size string) error {
	return s.h.SetSize(ctx, r.Number, size)
}

func (s FilesSource) SetSize(_ context.Context, r ref.Ref, size string) error {
	_, err := s.edit(r, func(f *taskFile) error {
		f.set("size", scalar(size))

		return nil
	})

	return err
}
