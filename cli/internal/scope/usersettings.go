package scope

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/facts"
)

// BoardSettings is what ~/.f10/board.md declares, one fact per group and
// one each for the repositories and the people, with every problem in it. A
// problem of one entry leaves the others standing, since a run that does not
// name the entry still works.
func BoardSettings() ([]facts.Fact, []string) {
	cfg, path, err := ReadBoardConfig()
	if err != nil {
		return nil, []string{err.Error()}
	}

	list, problems := groupSettings(cfg.Groups, path)
	origin := facts.DeclaredByUser(path)

	var repos []string

	for _, r := range cfg.Repos {
		if _, err := ParseRepo(r.Repo, r.Prefix); err != nil {
			problems = append(problems, fmt.Errorf("%s: repos: %w", path, err).Error())
		}

		shown := r.Repo
		if r.Prefix != "" {
			shown += " (prefix " + r.Prefix + ")"
		}

		repos = append(repos, shown)
	}

	if len(repos) > 0 {
		list = append(list, facts.Fact{Key: "repos", Value: strings.Join(repos, ", "), Origin: origin})
	}

	people := make([]string, 0, len(cfg.People))
	for _, p := range cfg.People {
		people = append(people, p.shown())
	}

	if len(people) > 0 {
		list = append(list, facts.Fact{Key: "people", Value: strings.Join(people, "; "), Origin: origin})
	}

	return list, problems
}

// shown is the person in one line: `ann (tracker Ann Lee, host annl)`.
func (p Person) shown() string {
	var known []string
	if p.Tracker != "" {
		known = append(known, "tracker "+p.Tracker)
	}

	if p.Host != "" {
		known = append(known, "host "+p.Host)
	}

	known = append(known, p.Emails...)
	if len(known) == 0 {
		return p.Name
	}

	return p.Name + " (" + strings.Join(known, ", ") + ")"
}

// StandupSettings is what ~/.f10/standup.md declares, the working days in
// force included, with every problem in it.
func StandupSettings() ([]facts.Fact, []string) {
	cfg, path, err := readStandupConfig()
	if err != nil {
		return nil, []string{err.Error()}
	}

	list, problems := groupSettings(cfg.Groups, path)

	days, err := ReadWorkdays()
	if err != nil {
		return list, append(problems, err.Error())
	}

	origin := facts.OriginOf(facts.OriginDefault)
	if cfg.Workdays != nil {
		origin = facts.DeclaredByUser(path)
	}

	var names []string

	for _, name := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
		if days[weekdays[name]] {
			names = append(names, name)
		}
	}

	return append([]facts.Fact{{Key: "workdays", Value: strings.Join(names, ", "), Origin: origin}}, list...), problems
}

func groupSettings(groups map[string][]string, path string) ([]facts.Fact, []string) {
	var (
		list     []facts.Fact
		problems []string
	)

	for _, name := range slices.Sorted(maps.Keys(groups)) {
		for _, entry := range groups[name] {
			if _, err := groupEntry(entry); err != nil {
				problems = append(problems, fmt.Errorf("%s: group %s: %w", path, name, err).Error())
			}
		}

		list = append(list, facts.Fact{
			Key: "groups." + name, Value: strings.Join(groups[name], ", "), Origin: facts.DeclaredByUser(path),
		})
	}

	return list, problems
}
