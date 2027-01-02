package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/remote"
	"github.com/amberpixels/f10/cli/internal/runplan"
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

	// before the read, so an edit made while it runs is told to the page
	s.watch.hold(ctx, t)

	view := settings.ForAPI(ctx, t)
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

// ChangeSetting makes one change through the code the config command runs,
// and passes on its refusals in the same words.
func (s *projectService) ChangeSetting(
	ctx context.Context,
	req *connect.Request[f10v1.ChangeSettingRequest],
) (*connect.Response[f10v1.ChangeSettingResponse], error) {
	// the token check refuses a device already, and this one holds should a
	// listener ever serve the call without it
	if !daemon.OnMachine(ctx, req) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New(remote.OnlyHere()))
	}

	m := req.Msg

	switch {
	case m.GetMark() == "":
		return nil, invalid("the change names no mark: pass the one GetSettings gave for the file")
	case m.GetUnset() && m.GetValue() != "":
		return nil, invalid("the change has a value and unset: pass one of the two")
	}

	t, err := projectTarget(ctx, s.sup, m.GetProject(), "config")
	if err != nil {
		return nil, err
	}

	s.watch.hold(ctx, t)

	out, err := settings.Apply(ctx, t.Dir, settings.Change{
		Name: m.GetName(), Value: m.GetValue(), Unset: m.GetUnset(), User: m.GetPerson(),
		Yes: m.GetAgreed(), Mark: m.GetMark(), Rename: m.GetRename(),
	})
	if err != nil {
		return nil, changeRefused(err)
	}

	s.watch.look(t)

	name := m.GetName()
	if m.GetRename() != "" {
		name = "flows." + m.GetRename()
	}

	return connect.NewResponse(&f10v1.ChangeSettingResponse{
		Entry: entryMessage(settings.EntryOf(ctx, t.Reread(ctx), name, m.GetPerson())),
		Mark:  &f10v1.SettingsMark{File: out.File, Mark: out.Mark},
		Old:   out.Old, WasSet: out.Old != "", Written: out.Written, Notes: out.Notes,
	}), nil
}

// CheckSetting runs a change up to the write.
func (s *projectService) CheckSetting(
	ctx context.Context,
	req *connect.Request[f10v1.CheckSettingRequest],
) (*connect.Response[f10v1.CheckSettingResponse], error) {
	// as in ChangeSetting: the words of a mistake can quote the file
	if !daemon.OnMachine(ctx, req) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New(remote.OnlyHere()))
	}

	m := req.Msg
	if m.GetUnset() && m.GetValue() != "" {
		return nil, invalid("the change has a value and unset: pass one of the two")
	}

	t, err := projectTarget(ctx, s.sup, m.GetProject(), "config")
	if err != nil {
		return nil, err
	}

	out, err := settings.Try(ctx, t.Dir, settings.Change{
		Name: m.GetName(), Value: m.GetValue(), Unset: m.GetUnset(), User: m.GetPerson(), Rename: m.GetRename(),
	})
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&f10v1.CheckSettingResponse{
		Mistakes: mistakeMessages(out.Mistakes), Asks: out.Asks, Notes: out.Notes,
	}), nil
}

func mistakeMessages(list facts.MistakesError) []*f10v1.SettingMistake {
	out := make([]*f10v1.SettingMistake, 0, len(list))
	for _, m := range list {
		out = append(out, &f10v1.SettingMistake{
			Setting: m.Setting, Step: int32(m.Step + 1), Field: m.Field, Text: m.Text, //nolint:gosec // a flow's steps
		})
	}

	return out
}

// changeRefused is why a change was not made, its words kept.
func changeRefused(err error) error {
	code, detail := connect.CodeInvalidArgument, (*f10v1.SettingRefused)(nil)

	if stale, ok := errors.AsType[*settings.StaleError](err); ok {
		code, detail = connect.CodeAborted, &f10v1.SettingRefused{
			Now:  entryMessage(stale.Now),
			Mark: &f10v1.SettingsMark{File: stale.File.File, Mark: stale.File.Mark},
		}
	} else if ask, ok := errors.AsType[*settings.AskError](err); ok {
		code, detail = connect.CodeFailedPrecondition, &f10v1.SettingRefused{Asks: ask.Words}
	} else if wrong, ok := errors.AsType[*settings.WrongError](err); ok {
		detail = &f10v1.SettingRefused{Mistakes: mistakeMessages(wrong.Mistakes)}
	} else if _, ok := errors.AsType[flock.HeldError](err); ok {
		code = connect.CodeUnavailable
	}

	ce := connect.NewError(code, err)

	if detail != nil {
		if d, derr := connect.NewErrorDetail(detail); derr == nil {
			ce.AddDetail(d)
		}
	}

	return ce
}

//nolint:lostfield // the value goes as its text, field by field
func entryMessage(e settings.Entry) *f10v1.SettingEntry {
	out := &f10v1.SettingEntry{
		Name: e.Name, Label: e.Label, About: e.About, Group: e.Group, Kind: kindMessage(e.Kind),
		Default: e.Default, DefaultNote: e.DefaultNote, Places: e.Places, Person: e.Person,
		Value: e.Text, Note: e.Note, Origin: originMessage(e.Origin, e.File), Asks: e.Asks,
		Changeable: e.Cannot == "", WhyNot: e.Cannot, Writes: e.Writes, Withheld: e.Withheld,
		Part: e.Part, NoControl: e.NoControl, Idle: e.Idle, PartsJson: e.Parts,
	}

	out.Words = wordMessages(e.Kind.Choices, e.Words)

	for _, s := range e.Steps {
		out.Steps = append(out.Steps, stepMessage(s))
	}

	for _, k := range e.Keys {
		out.Keys = append(out.Keys, &f10v1.SettingWord{Value: k.Name, Label: k.Label, Line: k.About})
	}

	if f := e.Fallback; f != nil {
		out.Fallback = &f10v1.SettingFallback{
			Value: f.Text, Note: f.Note, Origin: originMessage(f.Origin, f.File),
		}
	}

	for _, one := range e.Entries {
		out.Entries = append(out.Entries, entryMessage(one))
	}

	return out
}

// wordMessages is each choice that has words, in the order of the choices.
func wordMessages(choices []string, words map[string]facts.Word) []*f10v1.SettingWord {
	var out []*f10v1.SettingWord

	for _, value := range choices {
		if w, ok := words[value]; ok {
			out = append(out, &f10v1.SettingWord{Value: value, Label: w.Label, Line: w.Line})
		}
	}

	return out
}

func stepMessage(s facts.Step) *f10v1.SettingFlowStep {
	out := &f10v1.SettingFlowStep{
		Name: s.Name, Label: s.Label, About: s.About, Stands: s.Stands,
		ArgLabel: s.ArgLabel, Example: s.Example, Several: s.Several, Own: s.Own,
	}

	for _, a := range s.Args {
		out.Args = append(out.Args, &f10v1.SettingWord{Value: a.Value, Label: a.Label, Line: a.Line})
	}

	return out
}

func kindMessage(s facts.Shape) *f10v1.SettingKind {
	out := &f10v1.SettingKind{Name: s.Name, Choices: s.Choices, Example: s.Example, Alone: s.Alone}

	for _, p := range s.Parts {
		part := &f10v1.SettingPart{
			Name: p.Name, Kind: kindMessage(p.Shape), Label: p.Label, About: p.About,
			Words: wordMessages(p.Shape.Choices, p.Words), NoControl: p.NoControl,
		}
		if p.Needs != nil {
			part.Needs, part.NeedsValue = p.Needs.Name, p.Needs.Is
		}

		out.Parts = append(out.Parts, part)
	}

	if s.Each != nil {
		out.Each = kindMessage(*s.Each)
	}

	return out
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

	// another device reads the areas in the lists, where they can be withheld
	var areas map[string]string
	if v.Whole {
		areas = v.FlowByArea
	}

	for _, name := range (&facts.Effective{Flows: v.Flows}).FlowNames() {
		out.Flows = append(out.Flows, &f10v1.SettingsFlow{
			Name: name, Steps: v.Flows[name].Written(), Taken: runplan.Taken(name, areas),
			KeepsName: name == facts.FlowDefault || name == runplan.LocalFlow, Always: name == facts.FlowDefault,
		})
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

	for _, e := range v.Entries {
		out.Entries = append(out.Entries, entryMessage(e))
	}

	for _, m := range v.Marks {
		out.Marks = append(out.Marks, &f10v1.SettingsMark{File: m.File, Mark: m.Mark})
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
	m.BuiltIn = o.Kind == facts.OriginBuiltin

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
