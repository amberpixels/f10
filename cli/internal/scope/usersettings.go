package scope

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/calendar"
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

	return boardSettings(cfg, path)
}

func boardSettings(cfg boardConfig, path string) ([]facts.Fact, []string) {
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

	return append([]facts.Fact{{Key: "workdays", Value: days.String(), Origin: origin}}, list...), problems
}

// CheckUserFile says what is wrong with the text of board.md or standup.md.
// The error is one that keeps the whole file unread, and each problem is one
// entry's.
func CheckUserFile(path string, data []byte) ([]string, error) {
	if filepath.Base(path) == BoardConfigFile {
		var cfg boardConfig
		if _, err := facts.DecodeUserFile(path, data, &cfg); err != nil {
			return nil, err
		}

		_, problems := boardSettings(cfg, path)

		return problems, cfg.check(path)
	}

	var cfg standupConfig
	if _, err := facts.DecodeUserFile(path, data, &cfg); err != nil {
		return nil, err
	}

	if cfg.Workdays != nil {
		if _, err := calendar.ParseWorkdays(cfg.Workdays); err != nil {
			return nil, fmt.Errorf("%s: workdays: %w", path, err)
		}
	}

	_, problems := groupSettings(cfg.Groups, path)

	return problems, nil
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
