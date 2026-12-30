package api

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/settings"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// GetSettings reads the project as the config command does, so a project
// with a wrong key is answered with the problem and not refused. The files
// are read on every call.
func (s *projectService) GetSettings(
	ctx context.Context,
	req *connect.Request[f10v1.GetSettingsRequest],
) (*connect.Response[f10v1.GetSettingsResponse], error) {
	t, err := projectTarget(ctx, s.sup, req.Msg.GetProject(), "config")
	if err != nil {
		return nil, err
	}

	view := settings.Of(ctx, t)
	res := &f10v1.GetSettingsResponse{}

	if daemon.OnMachine(ctx, req) {
		var b bytes.Buffer
		if err := ui.JSON(&b, view); err != nil {
			return nil, err
		}

		res.View = b.Bytes()
	} else {
		view = view.ForDevice()
	}

	res.Settings = settingsMessage(view)

	return connect.NewResponse(res), nil
}

func settingsMessage(v *settings.View) *f10v1.Settings {
	out := &f10v1.Settings{Whole: v.Whole, Project: settingMessages(v.Facts), Paces: paceMessages(v.Facts)}

	for _, f := range v.Fields {
		out.Sections = append(out.Sections, sectionMessage(f, !v.Whole))
	}

	if v.Whole {
		for _, f := range v.Unrecognized {
			out.Sections = append(out.Sections, sectionMessage(f, false))
		}
	} else if n := len(v.Unrecognized); n > 0 {
		out.Sections = append(out.Sections, &f10v1.Setting{
			Withheld: true, Count: int32(n), //nolint:gosec // a file's headings
			Origin: &f10v1.SettingOrigin{Set: true},
		})
	}

	for _, name := range (&facts.Effective{Flows: v.Flows}).FlowNames() {
		out.Flows = append(out.Flows, &f10v1.SettingsFlow{Name: name, Steps: v.Flows[name].Written()})
	}

	for _, l := range v.Layers {
		out.Layers = append(out.Layers, &f10v1.SettingsLayer{Label: l.Label, File: l.File})
	}

	for _, p := range v.Problems {
		out.Problems = append(out.Problems, &f10v1.SettingsProblem{
			Message: p.Message, Error: p.Error, File: cmp.Or(p.File, p.Project),
		})
	}

	for _, f := range v.Machine {
		m := &f10v1.SettingsFile{
			Name: f.Name, Path: f.Path, About: f.About, Exists: f.Exists,
			Settings: settingMessages(f.Settings),
		}

		for _, p := range f.Problems {
			m.Problems = append(m.Problems, &f10v1.SettingsProblem{Message: p, File: cmp.Or(f.Path, f.Name)})
		}

		out.Machine = append(out.Machine, m)
	}

	return out
}

// sectionMessage is one heading of project.md. A heading with nothing under
// it has nothing to withhold.
func sectionMessage(f facts.Field, withheld bool) *f10v1.Setting {
	return &f10v1.Setting{
		Key: f.Name, Value: f.Value, Withheld: withheld && f.Origin.Kind != facts.OriginAbsent,
		Origin: originMessage(f.Origin, f.Source),
	}
}

func settingMessages(list []settings.Setting) []*f10v1.Setting {
	out := make([]*f10v1.Setting, 0, len(list))
	for _, s := range list {
		out = append(out, settingMessage(s))
	}

	return out
}

func settingMessage(s settings.Setting) *f10v1.Setting {
	return &f10v1.Setting{
		Key: s.Key, Value: s.Value, About: s.About, Group: s.Group, Origin: originMessage(s.Origin, s.File),
		Overridden: s.Overridden, Withheld: s.Withheld, Count: int32(s.Count), //nolint:gosec // a file's keys
	}
}

//nolint:lostfield // the text words the kind and the detail
func originMessage(o facts.Origin, file string) *f10v1.SettingOrigin {
	m := &f10v1.SettingOrigin{Text: strings.TrimSpace(o.String()), Set: o.Declared(), Layer: o.Layer}
	if m.GetSet() {
		m.File = file
	}

	return m
}

// paceMessages gathers the paces.<name>.<step> settings by pace. A pace
// that changes nothing is one setting named after it alone.
func paceMessages(list []settings.Setting) []*f10v1.SettingsPace {
	var (
		out         []*f10v1.SettingsPace
		defaultPace = facts.DefaultPaceName
	)

	for _, s := range list {
		if s.Key == "pace" {
			defaultPace = s.Value
		}

		rest, ok := strings.CutPrefix(s.Key, "paces.")
		if !ok {
			continue
		}

		name, step, tuned := strings.Cut(rest, ".")

		i := slices.IndexFunc(out, func(p *f10v1.SettingsPace) bool { return p.GetName() == name })
		if i < 0 {
			i = len(out)
			out = append(out, &f10v1.SettingsPace{Name: name})
		}

		if tuned {
			change := settingMessage(s)
			change.Key = step
			out[i].Changes = append(out[i].Changes, change)
		} else {
			out[i].Origin = originMessage(s.Origin, s.File)
		}
	}

	for _, p := range out {
		p.Default = p.GetName() == defaultPace
	}

	return out
}
