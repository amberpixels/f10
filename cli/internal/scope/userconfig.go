package scope

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/calendar"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/fsx"
	"github.com/amberpixels/f10/cli/internal/projects"
	"github.com/amberpixels/f10/cli/internal/standup"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A standup's period and a board's scope are the person's, not a checkout's,
// so these files live in ~/.f10/, with an extension no project directory
// there carries.
const (
	StandupStateFile  = "standup.json" // the last reported standup; f10 writes it
	StandupConfigFile = "standup.md"   // the user's standup settings
	BoardConfigFile   = "board.md"     // the user's board settings
)

// ReadLastStandup is nil when none was reported; a file that does not read
// is an error, since dropping it would silently move the period.
func ReadLastStandup() (*standup.Last, error) {
	dir, err := storage.UserFilesDir()
	if err != nil {
		return nil, err
	}

	path := filepath.Join(dir, StandupStateFile)

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var last standup.Last
	if err := json.Unmarshal(data, &last); err != nil {
		return nil, fmt.Errorf("%s does not read as a reported standup (delete it to start over): %w", path, err)
	}

	if last.At.IsZero() || last.Since.IsZero() {
		return nil, fmt.Errorf("%s has no at or since (delete it to start over)", path)
	}

	return &last, nil
}

// WriteLastStandup replaces the stored standup through a rename, so a
// reader never sees half a file.
func WriteLastStandup(last standup.Last) error {
	dir, err := storage.UserFilesDir()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	data, err := json.MarshalIndent(last, "", "  ")
	if err != nil {
		return err
	}

	return fsx.WriteFile(filepath.Join(dir, StandupStateFile), append(data, '\n'), 0o600)
}

// standupConfig is the frontmatter of ~/.f10/standup.md. Unknown keys are
// refused, as project.md's are; the prose below the block is the skill's.
type standupConfig struct {
	Workdays []string            `yaml:"workdays"`
	Groups   map[string][]string `yaml:"groups"` // a name to the paths and globs of its checkouts
}

type boardConfig struct {
	Groups map[string][]string `yaml:"groups"`
	Repos  []repoEntry         `yaml:"repos"`
	People []Person            `yaml:"people"`
}

type Person struct {
	Name    string   `yaml:"name"`
	Tracker string   `yaml:"tracker"`
	Host    string   `yaml:"host"`
	Emails  []string `yaml:"emails"`
}

// A repoEntry is a string, `github.com/acme/widgets`, or a map adding the
// task id `prefix`, for a name that derives the wrong one.
type repoEntry struct {
	Repo   string `yaml:"repo"`
	Prefix string `yaml:"prefix"`
}

func (r *repoEntry) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		r.Repo = node.Value

		return nil
	}

	type plain repoEntry

	return node.Decode((*plain)(r))
}

// ReadUserConfig leaves cfg as it was for a missing file or one with no
// frontmatter. Each caller reads only the key it needs, so a broken file
// fails only a run that uses it.
func ReadUserConfig(file string, cfg any) (string, error) {
	dir, err := storage.UserFilesDir()
	if err != nil {
		return "", err
	}

	path, _, err := facts.ReadUserFile(dir, file, cfg)

	return path, err
}

func readStandupConfig() (standupConfig, string, error) {
	var cfg standupConfig

	path, err := ReadUserConfig(StandupConfigFile, &cfg)

	return cfg, path, err
}

// ReadBoardConfig is ~/.f10/board.md, with the people every run reads
// checked; a repository entry is read only by the --all run that uses it.
func ReadBoardConfig() (boardConfig, string, error) {
	var cfg boardConfig

	path, err := ReadUserConfig(BoardConfigFile, &cfg)
	if err != nil {
		return cfg, path, err
	}

	return cfg, path, cfg.check(path)
}

func (cfg boardConfig) check(path string) error {
	for i, p := range cfg.People {
		if strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("%s: people[%d] has no name", path, i)
		}
	}

	return nil
}

// ReadWorkdays is Monday to Friday when standup.md is missing or does not say.
func ReadWorkdays() (calendar.Workdays, error) {
	cfg, path, err := readStandupConfig()
	if err != nil {
		return calendar.Workdays{}, err
	}

	if cfg.Workdays == nil {
		return calendar.DefaultWorkdays(), nil
	}

	w, err := calendar.ParseWorkdays(cfg.Workdays)
	if err != nil {
		return calendar.Workdays{}, fmt.Errorf("%s: workdays: %w", path, err)
	}

	return w, nil
}

// CalendarOf is the project's working days, nil when it has none. With no key
// declared, savedDay says the project planned by the day before the key
// existed, and it gets the machine's days. The API, the config and the
// standup all ask it.
func CalendarOf(c facts.Calendar, savedDay bool) (*calendar.Week, error) {
	week := &calendar.Week{Days: c.Days, Starts: c.Starts}

	switch {
	case c.Mode == facts.CalendarDays:
		return week, nil
	case c.Mode == facts.CalendarOn, c.Mode == "" && savedDay:
		days, err := ReadWorkdays()
		if err != nil {
			return nil, err
		}

		week.Days = days

		return week, nil
	default:
		return nil, nil //nolint:nilnil // a project with no calendar
	}
}

// ReadGroups: a glob keeps the checkouts it matches and skips the rest; a
// plain path that is not a checkout is an error, since the user named it.
// The user declared each entry, so this is not the walk F10_ROOTS fences.
func ReadGroups(file string, names []string) ([]scopeItem, error) {
	groups, path, err := userGroups(file)
	if err != nil {
		return nil, err
	}

	var items []scopeItem

	for _, name := range names {
		entries, ok := groups[name]
		if !ok {
			declared := slices.Sorted(maps.Keys(groups))
			if len(declared) == 0 {
				return nil, fmt.Errorf("no group %q: %s declares no groups (see docs/cli.md)", name, path)
			}

			return nil, fmt.Errorf("no group %q in %s (declared: %s)", name, path, strings.Join(declared, ", "))
		}

		for _, entry := range entries {
			found, err := groupEntry(entry)
			if err != nil {
				return nil, fmt.Errorf("%s: group %s: %w", path, name, err)
			}

			items = append(items, found...)
		}
	}

	return items, nil
}

// GroupMembers is the checkouts and the repository ids of the named groups
// of ~/.f10/board.md, for a reader that matches projects it already knows.
func GroupMembers(names []string) ([]string, []string, error) {
	items, err := ReadGroups(BoardConfigFile, names)
	if err != nil {
		return nil, nil, err
	}

	var dirs, ids []string

	for _, it := range items {
		if it.Repo != nil {
			ids = append(ids, it.Repo.ID())
		} else {
			dirs = append(dirs, it.Dir)
		}
	}

	return dirs, ids, nil
}

// userGroups is the groups one user file declares, read with that file's
// own keys so an unknown one is still refused.
func userGroups(file string) (map[string][]string, string, error) {
	if file == BoardConfigFile {
		cfg, path, err := ReadBoardConfig()

		return cfg.Groups, path, err
	}

	cfg, path, err := readStandupConfig()

	return cfg.Groups, path, err
}

func groupEntry(entry string) ([]scopeItem, error) {
	entry = strings.TrimSpace(entry)

	if isRepoEntry(entry) {
		r, err := ParseRepo(entry, "")
		if err != nil {
			return nil, err
		}

		return []scopeItem{{Repo: &r}}, nil
	}

	p, err := target.ExpandHome(entry)
	if err != nil {
		return nil, err
	}

	if !filepath.IsAbs(p) {
		return nil, fmt.Errorf("%q is not an absolute path (start it with / or ~/)", entry)
	}

	if !strings.ContainsAny(p, "*?[") {
		if !projects.IsCheckout(p) {
			return nil, fmt.Errorf("%s is not a git checkout", p)
		}

		return []scopeItem{{Dir: p}}, nil
	}

	matches, err := filepath.Glob(p)
	if err != nil {
		return nil, fmt.Errorf("bad glob %q: %w", entry, err)
	}

	var out []scopeItem

	for _, m := range matches {
		if projects.IsCheckout(m) {
			out = append(out, scopeItem{Dir: m})
		}
	}

	return out, nil
}
