package facts

import (
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/layout"
	"github.com/amberpixels/f10/cli/internal/probe"
)

func TestScaffoldSections(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		lay         *layout.Layout
		pb          *probe.Probes
		wantSection []string
		wantOmitted []string
		wantIn      []string
		wantNotIn   []string
		storage     string // out-of-tree declares itself by location, which Build reads off the layers
	}{
		{
			name: "github checkout with a stack and a justfile",
			lay:  &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"},
			pb: &probe.Probes{
				Host:  "github.com",
				CLI:   probe.Signal{Value: "gh", Evidence: "well-known host github.com"},
				Stack: []probe.Signal{{Value: "Go", Evidence: "go.mod"}},
				Verify: []probe.Signal{
					{
						Value:    "just lint / just test",
						Commands: []string{"just lint", "just test"},
						Evidence: "justfile",
					},
				},
			},
			wantSection: []string{"Project", "Tracker", "Hosting & PR", "Verify"},
			wantOmitted: []string{"Roles", "Review", "Guardrails"},
			wantIn: []string{
				"# demo · f10 project instructions",
				"visibility: stealth",
				"kind: github",
				"id: DEM-###",
				"Issues on github.com, read and created by `f10 task read` and `f10 task create`",
				"github.com. Open PRs with `f10 pr create`.",
				"`just lint` / `just test`",
				"storage: in-repo",
			},
			// the evidence that found a value is a provenance column, never a declared fact
			wantNotIn: []string{"go.mod", "justfile", "(via gh)", "TODO"},
		},
		{
			name: "github checkout with a Claude review workflow",
			lay:  &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"},
			pb: &probe.Probes{
				Host: "github.com",
				CLI:  probe.Signal{Value: "gh", Evidence: "well-known host github.com"},
				Review: &probe.Review{
					Reviewer: "claude[bot]",
					Trigger:  "automatic",
					Workflow: ".github/workflows/review.yml",
				},
			},
			wantSection: []string{"Tracker", "Hosting & PR"},
			wantOmitted: []string{"Project", "Roles", "Verify", "Guardrails"},
			wantIn: []string{
				"review:",
				"reviewer: bot `claude[bot]`",
				"arrives: issue comment",
				"trigger: automatic, on open and on push",
				"done: posted, reaction `eyes`",
				"settled: reaction `rocket`",
			},
			wantNotIn: []string{"review.yml", "@claude", "## Review"},
		},
		{
			name: "manual review workflow names the mention",
			lay:  &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"},
			pb: &probe.Probes{
				Host: "github.com",
				CLI:  probe.Signal{Value: "gh", Evidence: "well-known host github.com"},
				Review: &probe.Review{
					Reviewer: "github-actions[bot]",
					Trigger:  "manual",
					Mention:  "@reviewbot",
					Workflow: "w.yml",
				},
			},
			wantIn: []string{"bot `github-actions[bot]`", "trigger: manual, comment `@reviewbot` on the PR"},
		},
		{
			name: "gitlab checkout",
			lay:  &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"},
			pb: &probe.Probes{
				Host:  "gitlab.com",
				CLI:   probe.Signal{Value: "glab", Evidence: "well-known host gitlab.com"},
				Stack: []probe.Signal{{Value: "Ruby", Evidence: "Gemfile"}},
			},
			wantSection: []string{"Project", "Tracker", "Hosting & PR"},
			wantOmitted: []string{"Roles", "Verify", "Review", "Guardrails"},
			wantIn: []string{
				"kind: gitlab",
				"id: DEM-###",
				"Issues on gitlab.com",
				"Open MRs with `f10 pr create`.",
				"Ruby.",
			},
		},
		{
			name:        "no remote, no markers: only what has a defined default",
			lay:         &layout.Layout{Project: "bare", StorageRoot: "/repo/.f10"},
			pb:          &probe.Probes{CLI: probe.Signal{Value: "none", Evidence: "no origin remote"}},
			wantSection: []string{},
			wantIn:      []string{"visibility: stealth", "storage: in-repo"},
			wantOmitted: []string{
				"Project", "Roles", "Tracker", "Hosting & PR",
				"Verify", "Review", "Guardrails",
			},
			wantNotIn: []string{"## Project", "## Tracker", "## Hosting & PR", "## Verify"},
		},
		{
			name: "unknown routing leaves the tracker to a human",
			lay:  &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"},
			pb: &probe.Probes{
				Host: "git.example.com",
				CLI:  probe.Signal{Value: "unknown", Evidence: "neither gh nor glab is logged in to git.example.com"},
			},
			wantSection: []string{},
			wantNotIn:   []string{"## Tracker", "## Hosting & PR", "neither gh nor glab"},
		},
		{
			name:    "out-of-tree storage names itself and its root",
			lay:     &layout.Layout{Project: "demo", StorageRoot: "/home/e/.f10/demo"},
			pb:      &probe.Probes{CLI: probe.Signal{Value: "none", Evidence: "no origin remote"}},
			storage: "out-of-tree",
			wantIn:  []string{"storage: out-of-tree"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eff := Build(tc.lay, tc.pb, "")
			if tc.storage != "" {
				eff.Storage = tc.storage
			}

			d, err := Scaffold(tc.lay, tc.pb, eff)
			if err != nil {
				t.Fatal(err)
			}

			if tc.wantSection != nil && !slices.Equal(d.Sections, tc.wantSection) {
				t.Errorf("sections = %v, want %v", d.Sections, tc.wantSection)
			}

			if tc.wantOmitted != nil && !slices.Equal(d.Omitted, tc.wantOmitted) {
				t.Errorf("omitted = %v, want %v", d.Omitted, tc.wantOmitted)
			}

			for _, want := range tc.wantIn {
				if !contains(d.Markdown, want) {
					t.Errorf("markdown missing %q:\n%s", want, d.Markdown)
				}
			}

			for _, unwanted := range tc.wantNotIn {
				if contains(d.Markdown, unwanted) {
					t.Errorf("markdown carries %q:\n%s", unwanted, d.Markdown)
				}
			}
		})
	}
}

// The promotion this whole command exists for: what detection found this
// run must read back as a declared fact the next one, with the sub-facts
// intact. A renderer that drifts from the parsers fails here first.
func TestScaffoldRoundTrip(t *testing.T) {
	t.Parallel()

	detected := &probe.Probes{
		Host:  "github.com",
		CLI:   probe.Signal{Value: "gh", Evidence: "well-known host github.com"},
		Stack: []probe.Signal{{Value: "Go", Evidence: "go.mod"}},
		Verify: []probe.Signal{
			{Value: "just lint / just test", Commands: []string{"just lint", "just test"}, Evidence: "justfile"},
		},
		Review: &probe.Review{
			Reviewer: "claude[bot]",
			Trigger:  "automatic, manual",
			Mention:  "@claude",
			Workflow: "w.yml",
		},
	}

	before := Build(&layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"}, detected, "")
	d, err := Scaffold(&layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"}, detected, before)
	if err != nil {
		t.Fatal(err)
	}

	declaring := &layout.Layout{
		Project:     "demo",
		StorageRoot: "/repo/.f10",
		Layers:      []layout.Layer{{Label: "main", Dir: dirWithProjectMD(t, d.Markdown)}},
	}

	after := Build(declaring, detected, "")

	for _, name := range d.Sections {
		if f := fieldByName(t, after, name); f.Origin.String() != "declared (main)" {
			t.Errorf("%s reads %q after init wrote it, want declared (main)", name, f.Origin)
		}
	}

	if after.TrackerKind != before.TrackerKind || after.IDPrefix != before.IDPrefix {
		t.Errorf("tracker sub-facts drifted: %q/%q, want %q/%q",
			after.TrackerKind, after.IDPrefix, before.TrackerKind, before.IDPrefix)
	}

	if f := factFor(t, after, "tracker.title"); after.TitleTemplate != "{id}: {title}" ||
		f.Origin.Kind != OriginDeclared || !strings.Contains(d.Markdown, `title: '{id}: {title}'`) &&
		!strings.Contains(d.Markdown, `title: "{id}: {title}"`) {
		t.Errorf("tracker.title reads %q (%+v) after init wrote:\n%s", after.TitleTemplate, f, d.Markdown)
	}

	if after.Review != before.Review {
		t.Errorf("review facts drifted:\n got %+v\nwant %+v", after.Review, before.Review)
	}

	if after.Visibility != before.Visibility || after.Storage != before.Storage {
		t.Errorf("visibility/storage drifted: %q/%q, want %q/%q",
			after.Visibility, after.Storage, before.Visibility, before.Storage)
	}

	// what init writes reads back clean: nothing from prose, nothing twice
	if len(after.Problems) > 0 {
		t.Errorf("init wrote a file with problems: %+v", after.Problems)
	}

	// the title heading carries no body, so it opens no section the
	// contract does not know
	if len(after.Unrecognized) > 0 {
		t.Errorf("init wrote unrecognized sections: %+v", after.Unrecognized)
	}
}

// init under a team's edition claims the repo for it, and raw f10's init
// claims nothing.
func TestScaffoldEdition(t *testing.T) { //nolint:paralleltest // sets the process edition
	lay := &layout.Layout{Project: "demo", StorageRoot: "/repo/.f10"}
	pb := &probe.Probes{CLI: probe.Signal{Value: "gh"}}

	d, err := Scaffold(lay, pb, Build(lay, pb, ""))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(d.Markdown, "edition:") {
		t.Errorf("the default edition claimed the repo:\n%s", d.Markdown)
	}

	acme, err := edition.Parse("acme")
	if err != nil {
		t.Fatal(err)
	}

	edition.SetProcess(acme)
	t.Cleanup(func() { edition.SetProcess(edition.Default) })

	if d, err = Scaffold(lay, pb, Build(lay, pb, "")); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(d.Markdown, "edition: acme\n") || !slices.Contains(d.Keys, "edition") {
		t.Errorf("init under acme wrote keys %v:\n%s", d.Keys, d.Markdown)
	}
}
