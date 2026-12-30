package settings

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/facts"
)

// layerLabels are the layer names an origin may carry. Any other label
// could be a path, so another device is not told it.
var layerLabels = []string{edition.BakedLayer, "main", "checkout", "worktree", "out-of-tree", "user"}

// ForDevice is the view as another device reads it, built from nothing, so
// a field this function does not name never leaves the machine. A setting
// keeps its name and origin, and its value only where facts.About shares it.
func (v *View) ForDevice() *View {
	// a refused value can be anything somebody pasted, and which one it is
	// stands only in the message, so a file with an error shares no value
	broken := map[string]bool{}

	for _, p := range v.Problems {
		if p.Error {
			broken[baseOf(cmp.Or(p.File, p.Project))] = true
		}
	}

	out := &View{Facts: sharedSettings("", v.Facts, broken)}

	if slices.ContainsFunc(out.Facts, func(s Setting) bool { return s.Key == "flows" && !s.Withheld }) {
		out.Flows = v.Flows
	}

	for _, l := range v.Layers {
		out.Layers = append(out.Layers, Layer{Label: labelOf(l.Label), File: baseOf(l.File)})
	}

	for _, f := range v.Fields {
		out.Fields = append(out.Fields, facts.Field{Name: f.Name, Origin: sharedOrigin(f.Origin), Prose: f.Prose})
	}

	// a heading of the project's own can say anything, so only how many
	for range v.Unrecognized {
		out.Unrecognized = append(out.Unrecognized, facts.Field{})
	}

	for _, p := range v.Problems {
		out.Problems = append(out.Problems, facts.Problem{
			Error: p.Error, Project: baseOf(cmp.Or(p.File, p.Project)), Edition: p.Edition,
		})
	}

	for _, f := range v.Machine {
		out.Machine = append(out.Machine, MachineFile{
			Name: f.Name, About: f.About, Exists: f.Exists, Command: f.Command,
			Settings: sharedSettings(f.Name, f.Settings, broken),
			Problems: make([]string, len(f.Problems)),
		})
	}

	return out
}

// sharedSettings is list with the values nobody marked as shared left out,
// and a family whose names are data folded into one setting with a count.
// broken are the files with an error, by name.
func sharedSettings(file string, list []Setting, broken map[string]bool) []Setting {
	var out []Setting

	for _, s := range list {
		about, known := facts.Describe(file, s.Key)

		cut := Setting{
			Key: s.Key, Origin: sharedOrigin(s.Origin),
			Group: s.Group, About: s.About, File: baseOf(s.File), Overridden: s.Overridden,
		}

		refused := s.File != "" && broken[baseOf(s.File)]

		if known && about.Shared && !refused {
			cut.Value = s.Value
			out = append(out, cut)

			continue
		}

		cut.Withheld = true

		if !known || about.NameHidden || refused && about.Family {
			cut.Key = about.Key
			cut.Count = 1

			if i := slices.IndexFunc(out, func(o Setting) bool { return o.Count > 0 && o.Key == cut.Key }); i >= 0 {
				out[i].Count++

				continue
			}
		}

		out = append(out, cut)
	}

	return out
}

// sharedOrigin is o without the path or the project's name it may hold.
func sharedOrigin(o facts.Origin) facts.Origin {
	return facts.Origin{Kind: o.Kind, Layer: labelOf(o.Layer), Frontmatter: o.Frontmatter}
}

func labelOf(label string) string {
	if slices.Contains(layerLabels, label) {
		return label
	}

	return ""
}

func baseOf(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}

	return filepath.Base(path)
}
