package settings

import (
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/atlas"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// A MachineFile is one of the user's own files, which every project here
// shares, with what it sets. Its problems stop no command by themselves:
// those of a file that does are in the view's own problems too.
type MachineFile struct {
	Name     string    `json:"name"` // the path under the user's directory, such as paces.md
	Path     string    `json:"path"`
	About    string    `json:"about"`
	Exists   bool      `json:"exists"`
	Settings []Setting `json:"settings,omitempty"`
	Problems []string  `json:"problems,omitempty"`
}

// machine is every file of the user's in dir, in the order they are listed.
// A file with a problem of its own shape shows no settings, since none of
// them is in use.
func machine(dir string) []MachineFile {
	shared, refused := facts.UserFacts(dir)

	// what one of the three files the project's layers lie over holds
	layered := func(name string) ([]facts.Fact, []string) {
		var (
			list     []facts.Fact
			problems []string
		)

		for _, p := range refused {
			if p.File == filepath.Join(dir, name) {
				problems = append(problems, p.Message)
			}
		}

		for _, f := range shared {
			if f.Origin.Detail == filepath.Join(dir, name) {
				list = append(list, f)
			}
		}

		return list, problems
	}

	files := []struct {
		name, about string
		read        func(name string) ([]facts.Fact, []string)
	}{
		{facts.UserAgentsFile, "The agent profiles every project starts from", layered},
		{facts.UserPacesFile, "Your own paces, and the pace a run takes", layered},
		{
			facts.UserInboxFile, "How asks, halts and ends reach you",
			func(name string) ([]facts.Fact, []string) {
				list, problems := layered(name)

				return inboxSettings(dir, list, problems)
			},
		},
		{
			facts.UserBoardFile, "What the board reads beyond one project, and who is who",
			func(string) ([]facts.Fact, []string) { return scope.BoardSettings() },
		},
		{
			facts.UserStandupFile, "Your working days and what a standup covers",
			func(string) ([]facts.Fact, []string) { return scope.StandupSettings() },
		},
		{
			facts.UserAtlasFile, "What you say about each project",
			func(string) ([]facts.Fact, []string) { return atlasSettings() },
		},
		{
			facts.UserRemoteFile,
			"How your other devices and the browser reach the daemon; `" + edition.CLI() + " remote` writes it too",
			func(string) ([]facts.Fact, []string) { return remoteSettings(dir) },
		},
	}

	out := make([]MachineFile, 0, len(files))

	for _, f := range files {
		m := MachineFile{
			Name: f.name, Path: filepath.Join(dir, filepath.FromSlash(f.name)), About: f.about,
		}

		_, err := os.Stat(m.Path)
		m.Exists = err == nil

		list, problems := f.read(f.name)
		m.Problems = problems

		for _, fact := range list {
			m.Settings = append(m.Settings, setting(f.name, fact, nil))
		}

		out = append(out, m)
	}

	return out
}

// inboxSettings adds the notify command, which no project overrides, and
// the default of each key the file leaves out.
func inboxSettings(dir string, list []facts.Fact, problems []string) ([]facts.Fact, []string) {
	if len(problems) > 0 {
		return nil, problems
	}

	var inbox facts.UserInbox

	path, _, err := facts.ReadUserFile(dir, facts.UserInboxFile, &inbox)
	if err != nil {
		return nil, []string{err.Error()}
	}

	notify := facts.Fact{
		Key: "notify", Value: "a desktop notification", Origin: facts.OriginOf(facts.OriginDefault),
	}
	if inbox.Notify != "" {
		notify.Value, notify.Origin = inbox.Notify, facts.DeclaredByUser(path)
	}

	if len(list) == 0 {
		list = append(list, facts.Fact{
			Key: "reports", Value: facts.ReportsStatus, Origin: facts.OriginOf(facts.OriginDefault),
		})
	}

	return append([]facts.Fact{notify}, list...), nil
}

func atlasSettings() ([]facts.Fact, []string) {
	var decl atlas.Declared

	path, err := scope.ReadUserConfig(atlas.DeclaredFile, &decl)
	if err != nil {
		return nil, []string{err.Error()}
	}

	if err := decl.Check(); err != nil {
		return nil, []string{path + ": " + err.Error()}
	}

	var list []facts.Fact

	for _, key := range slices.Sorted(maps.Keys(decl.Projects)) {
		list = append(list, facts.Fact{
			Key: "projects." + key, Value: entryShown(decl.Projects[key]), Origin: facts.DeclaredByUser(path),
		})
	}

	return list, nil
}

// entryShown is what the atlas says of one project, in one line.
func entryShown(e atlas.Entry) string {
	var parts []string

	add := func(label, value string) {
		if value != "" {
			parts = append(parts, label+": "+value)
		}
	}

	add("role", e.Role)
	add("status", e.Status)
	add("tagline", e.Tagline)
	add("alias", e.Alias)

	if e.Public {
		parts = append(parts, "public")
	}

	for _, l := range e.Links {
		parts = append(parts, l.Relation+" "+l.To)
	}

	return cmp.Or(strings.Join(parts, "; "), "nothing said")
}

// remoteSettings is the listener's setting. The tokens beside it are never read.
func remoteSettings(dir string) ([]facts.Fact, []string) {
	root := filepath.Join(dir, filepath.Dir(filepath.FromSlash(facts.UserRemoteFile)))

	cfg, err := remote.ReadConfig(root)
	if err != nil {
		return nil, []string{err.Error()}
	}

	path := filepath.Join(dir, filepath.FromSlash(facts.UserRemoteFile))

	// an off that somebody wrote is no default, which the read setting cannot tell
	var written map[string]json.RawMessage
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &written)
	}

	fact := func(key, value string) facts.Fact {
		origin := facts.OriginOf(facts.OriginDefault)
		if _, ok := written[key]; ok {
			origin = facts.DeclaredByUser(path)
		}

		return facts.Fact{Key: key, Value: value, Origin: origin}
	}

	return []facts.Fact{
		fact("enabled", onOff(cfg.Enabled)),
		fact("port", strconv.Itoa(cfg.ListenPort())),
		fact("mcp", onOff(cfg.MCP)),
		fact("local_port", strconv.Itoa(cmp.Or(max(cfg.LocalPort, 0), remote.DefaultLocalPort))),
	}, nil
}

func onOff(on bool) string {
	if on {
		return "on"
	}

	return "off"
}

// machineFiles reads the user's files, none when there is no home to hold them.
func machineFiles(project []Setting, problems []facts.Problem) []MachineFile {
	dir, err := storage.UserFilesDir()
	if err != nil {
		return nil
	}

	files := machine(dir)

	// a pace no layer knows shows only once the layers are merged
	for i, f := range files {
		for _, p := range problems {
			if p.Project == f.Path {
				files[i].Problems = append(files[i].Problems, p.Message)
			}
		}
	}

	// a project's own value is the one in force there, whatever a file says
	own := map[string]bool{}

	for _, s := range project {
		if s.Origin.Declared() && !s.Origin.ByUser() {
			own[s.Key] = true
		}
	}

	for _, f := range files {
		if !slices.Contains([]string{facts.UserAgentsFile, facts.UserPacesFile, facts.UserInboxFile}, f.Name) {
			continue
		}

		for i, s := range f.Settings {
			f.Settings[i].Overridden = own[s.Key]
		}
	}

	return files
}
