package skillrun

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/auditmap"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/skillargs"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A Skill is one that may be started on a project.
type Skill struct {
	Name string
	// parse reads its arguments and gives them back in its own words. The
	// caller may be a remote device, so only what parse built is ever typed
	// into the agent.
	parse func(args string) (string, error)
	// check refuses arguments that parse and yet would run nothing
	check func(ctx context.Context, src auditmap.Source, root storage.Root, args string) error
}

// skills is every skill that may be started.
var skills = []Skill{{Name: Audit, parse: parseAudit, check: checkAudit}}

// Audit is the audit skill's name.
const Audit = "audit"

// ErrNotListed is a skill that may not be started this way.
var ErrNotListed = errors.New("this skill cannot be started on a project")

// Listed is the names of the skills ed lets start.
func Listed(ed edition.Edition) []string {
	var out []string

	for _, s := range skills {
		if !ed.CutsSkill(s.Name) {
			out = append(out, s.Name)
		}
	}

	return out
}

// Find is the listed skill named name.
func Find(ed edition.Edition, name string) (Skill, error) {
	i := slices.IndexFunc(skills, func(s Skill) bool { return s.Name == name })
	if i < 0 || ed.CutsSkill(name) {
		return Skill{}, fmt.Errorf("%q: %w: the ones that can are %s", name, ErrNotListed,
			strings.Join(Listed(ed), ", "))
	}

	return skills[i], nil
}

// Args is raw as the skill reads it, refused when it is not its own.
func (s Skill) Args(raw string) (string, error) { return s.parse(raw) }

// Check refuses args that would run nothing at src's head.
func (s Skill) Check(ctx context.Context, src auditmap.Source, root storage.Root, args string) error {
	return s.check(ctx, src, root, args)
}

// Prompt is what the agent is started with.
func (s Skill) Prompt(ed edition.Edition, args string) string {
	return strings.TrimSpace(ed.Skill(s.Name)+" "+args) + " " + skillargs.DrivenMarker
}

func parseAudit(raw string) (string, error) {
	w, err := auditmap.ParseWindow(raw)

	return w.String(), err
}

func checkAudit(ctx context.Context, src auditmap.Source, root storage.Root, args string) error {
	w, err := auditmap.ParseWindow(args)
	if err != nil {
		return err
	}

	s, err := auditmap.Settle(ctx, src, root, w)
	if err != nil {
		return err
	}

	if s.Commits == 0 {
		return errors.New("nothing was committed in this window, so there is nothing to audit")
	}

	return nil
}
