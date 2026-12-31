package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/yamledit"
)

// A Value is one setting with what is in force. Text is what `set` takes, so
// it can be given back, where f10 config words some values for a person.
type Value struct {
	Name string `json:"name"`
	Text string `json:"value"`
	// Note says in words what applies where there is no value.
	Note   string       `json:"note,omitempty"`
	Origin facts.Origin `json:"origin"`
	File   string       `json:"file,omitempty"`

	Label       string      `json:"label"`
	About       string      `json:"about"`
	Kind        facts.Shape `json:"kind"`
	Default     string      `json:"default,omitempty"`
	DefaultNote string      `json:"defaultNote,omitempty"`
	Places      []string    `json:"places"` // project, person, or both
	ByHand      string      `json:"byHand,omitempty"`
	// Entries are the keys of a map, each a setting of its own
	Entries []Value `json:"entries,omitempty"`
}

// The places a setting can be written in.
const (
	placeProject = "project"
	placePerson  = "person"
)

func valueOf(p facts.Place) Value {
	v := Value{
		Name: p.Named, Label: p.Label, About: p.What, Kind: p.Kind.Shape(), ByHand: p.ByHand, Places: []string{},
		Origin: facts.OriginOf(facts.OriginDefault),
	}

	if p.Dotted() == p.Key {
		v.Default, v.DefaultNote = p.Default, p.DefaultNote
	}

	if p.Project {
		v.Places = append(v.Places, placeProject)
	}

	if p.User != "" {
		v.Places = append(v.Places, placePerson)
	}

	return v
}

// Get is the setting called name: the value in force in the project t names,
// or with user what the user's own file says.
func Get(ctx context.Context, t *target.Target, name string, user bool) (Value, error) {
	p, err := facts.Find(name, user)
	if err != nil {
		return Value{}, err
	}

	if p.File != "" {
		return getUser(p)
	}

	v := valueOf(p)
	v.Text, v.Origin = inForce(ctx, t, t.Effective, p)
	v.File = fileOf(v.Origin, layersOf(t.Layout))

	if v.Text == "" {
		v.Note = noteOf(p)
	}

	for _, key := range entryKeys(t.Effective, p) {
		if entry, err := Get(ctx, t, name+"."+key, false); err == nil {
			v.Entries = append(v.Entries, entry)
		}
	}

	return v, nil
}

// inForce is the value in force at p in t's project, read as eff.
func inForce(ctx context.Context, t *target.Target, eff *facts.Effective, p facts.Place) (string, facts.Origin) {
	// working days can be on with no key, for a project that saved a Day
	if p.Dotted() == facts.KeyWorkdays && eff.Calendar.Mode == "" && savedDay(ctx, t) {
		return facts.CalendarOn, facts.OriginOf(facts.OriginSavedDay)
	}

	return eff.InForce(p)
}

func noteOf(p facts.Place) string {
	if p.Dotted() == p.Key {
		return p.DefaultNote
	}

	return ""
}

// entryKeys are the keys a map has, whichever layers set them.
func entryKeys(eff *facts.Effective, p facts.Place) []string {
	if !slices.Contains([]string{"map", "fields"}, p.Kind.Shape().Name) {
		return nil
	}

	seen := map[string]bool{}
	prefix := p.Dotted() + "."

	for _, f := range eff.Facts {
		if rest, ok := strings.CutPrefix(f.Key, prefix); ok {
			// a map of maps lists its own keys, and each of them the next
			if first, _, more := strings.Cut(rest, "."); more && holdsMaps(p) {
				rest = first
			}

			seen[rest] = true
		}
	}

	if p.Dotted() == "flows" {
		for name := range eff.Flows {
			seen[name] = true
		}
	}

	n, _ := eff.Written(p)
	for _, key := range keysOf(n) {
		seen[key] = true
	}

	return slices.Sorted(maps.Keys(seen))
}

func holdsMaps(p facts.Place) bool {
	each := p.Kind.Shape().Each

	return each != nil && slices.Contains([]string{"map", "fields"}, each.Name)
}

func keysOf(n *yaml.Node) []string {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}

	var keys []string
	for i := 0; i < len(n.Content); i += 2 {
		keys = append(keys, n.Content[i].Value)
	}

	return keys
}

// getUser is what the user's own file says of a setting.
func getUser(p facts.Place) (Value, error) {
	v := valueOf(p)

	dir, err := storage.UserFilesDir()
	if err != nil {
		return v, err
	}

	path := filepath.Join(dir, filepath.FromSlash(p.File))

	if p.File == facts.UserRemoteFile {
		keys, err := remote.ReadKeys(filepath.Dir(path))
		if err != nil {
			return v, err
		}

		v.Text = cmp.Or(remoteText(keys[p.Path[0]]), p.Default)
		if _, ok := keys[p.Path[0]]; ok {
			v.Origin, v.File = facts.DeclaredByUser(path), path
		}

		return v, nil
	}

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return v, err
	}

	_, block, _, err := splitFile(path, data)
	if err != nil {
		return v, err
	}

	root, err := yamledit.Parse(block)
	if err != nil {
		return v, brokenError(path, err.Error())
	}

	n := yamledit.Lookup(root, p.PathIn(root))
	if n == nil {
		if v.Text = v.Default; v.Text == "" {
			v.Note = noteOf(p)
		}

		return v, nil
	}

	v.Text, v.Origin, v.File = p.Kind.Format(n), facts.DeclaredByUser(path), path

	for _, key := range keysOf(n) {
		one, err := facts.Find(p.Named+"."+key, true)
		if err != nil {
			continue
		}

		if entry, err := getUser(one); err == nil {
			v.Entries = append(v.Entries, entry)
		}
	}

	return v, nil
}

// remoteText is a value of the listener's setting, which is JSON.
func remoteText(raw json.RawMessage) string {
	switch text := string(raw); text {
	case "true":
		return "on"
	case "false":
		return "off"
	case "null", "0":
		return ""
	default:
		return text
	}
}

func brokenError(path, why string) error {
	return errors.New("nothing was written, because " + path + " has a mistake in it already:\n" + why +
		"\nCorrect it by hand first; `" + edition.CLI() + " config` shows what is wrong")
}
