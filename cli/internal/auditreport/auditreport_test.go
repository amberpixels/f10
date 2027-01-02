package auditreport_test

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/auditreport"
)

func count(n *int) string {
	if n == nil {
		return "?"
	}

	return strconv.Itoa(*n)
}

// row is a finding on one line: number, ids, state, severity, title.
func row(f *auditreport.Finding) string {
	s := strings.Join([]string{f.Number, strings.Join(f.IDs, " "), f.State, f.Severity, f.Title}, "|")
	if f.Same != nil {
		s += " = " + f.Same.Name()
	}

	return s
}

func rows(r *auditreport.Report) []string {
	var out []string

	for _, s := range r.Sections {
		for _, b := range s.Blocks {
			if b.Finding != nil {
				out = append(out, row(b.Finding))
			}
		}
	}

	return out
}

func TestShapes(t *testing.T) {
	for name, tc := range map[string]struct {
		text     string
		bugs     string
		findings string
		want     []string
	}{
		"headings, a group of low bugs, and levels alone": {
			text: "window: v1\n\n# Audit\n\n## Verdict\n\nFine.\n\n## Bugs\n\n" +
				"### B1 - a cart keeps - of all things - a sold seat - verified in code, order assumed\n- ids: cart-1\n- severity: high\n" +
				"- where: cart/seat.go:12, cart/hold.go:4\n- The hold is never dropped.\n\n" +
				"### Low bugs\n- B2 - reported - `a.b` is read twice. ids: feed-1, feed-2. where: feed/read.go:3-9.\n\n" +
				"## Phases\n\n### Phase 1\n\n#### Cluster A - holds (heavy)\nTarget: one hold.\n\n" +
				"- cart-1 (B1) - high - small - depends: none - risk: none.\n  where: cart/seat.go:12.\n  target: drop it on sale.\n" +
				"- feed-1 and its copies (B2) - low - small\n  target: read once.\n" +
				"- cart-2, cart-3 - medium - small - depends: cart-1\n  target: one clock.\n",
			bugs: "2", findings: "3",
			want: []string{
				"B1|cart-1|verified|high|a cart keeps - of all things - a sold seat",
				"B2|feed-1 feed-2|reported||`a.b` is read twice",
				"B1|cart-1||high|drop it on sale = B1",
				"B2|feed-1||low|read once = B2",
				"|cart-2 cart-3||medium|one clock",
			},
		},
		"bold paragraphs": {
			text: "## Bugs\n\n**B1. A tag shows twice** - verified (ui-1).\n`ui/tag.go:4`: it is kept.\n\nMore.\n\n" +
				"**B2 · a name is cut** - reported\n- `ui/name.go:9`: too short.\n- Test gap: none.\n\n" +
				"## Phases\n\n### Phase 1\n\n#### Theme A: tags\n- **ui-1** (B1). severity: low. bug: yes.\n  target: keep one.\n\n" +
				"**ui-2** (B2) - severity: medium · bug: yes\n- where: `ui/name.go:9`\n- target: measure it.\n\n" +
				"**ui-3** (also api-9) - severity: low\n- target: rename it.\n",
			bugs: "2", findings: "3",
			want: []string{
				"B1|ui-1|verified||A tag shows twice",
				"B2||reported||a name is cut",
				"B1|ui-1||low|keep one = B1",
				"B2|ui-2||medium|measure it = B2",
				"|ui-3||low|rename it",
			},
		},
		"bold bullets under bold clusters": {
			text: "## Bugs\n\n- **B1 - verified.** A boat leaves early (boat-1).\n  - Where: `boat/go.go:7`.\n" +
				"- **boat-2 - verified, fixed.** A boat never leaves. It was the tide.\n" +
				"- **boat-3** (high, reported) - a boat leaves twice.\n" +
				"- **verified** - A boat is late (boat-4, tide-1).\n  `boat/late.go:2`\n\n" +
				"## Phases\n\n### Phase 1\n\n**Cluster A - boats** (heavy)\n- boat-1 / tide-9\n  - severity: medium. bug: yes.\n  - target: wait.\n" +
				"- boat-2: medium, bug. Where: `boat/go.go:9`. Target: a tide table. Size: small.\n" +
				"- prose-1, low: `docs/boat.md:3`. Say when it leaves.\n\nEvery item is small.\n",
			bugs: "4", findings: "5",
			want: []string{
				"B1|boat-1|verified||A boat leaves early",
				"|boat-2|fixed||A boat never leaves",
				"|boat-3|reported|high|a boat leaves twice",
				"|boat-4 tide-1|verified||A boat is late",
				"|boat-1 tide-9||medium|wait = B1",
				"|boat-2||medium|a tide table = boat-2",
				"|prose-1||low|Say when it leaves",
			},
		},
		"a bug: yes that no bug lists is a finding of its own": {
			text: "## Bugs\n\n- **a-1** (low, verified) - one\n\n## Phases\n\n- **a-1** - low - target: x - bug: yes.\n- **a-2** - low - target: y - bug: yes.\n",
			bugs: "1", findings: "2",
			want: []string{"|a-1|verified|low|one", "|a-1||low|x = a-1", "|a-2||low|y"},
		},
		"an id on two bugs goes to the one with the same ids": {
			text: "## Bugs\n\n- **verified** - one (a-1, b-1)\n- **reported** - two (b-1)\n\n## Phases\n\n- **b-1** - severity: low\n  target: t.\n- **a-1** - severity: low\n  target: u.\n",
			bugs: "2", findings: "2",
			want: []string{"|a-1 b-1|verified||one", "|b-1|reported||two", "|b-1||low|t = b-1", "|a-1||low|u = a-1, b-1"},
		},
		"the step's shape keeps a title that reads like a state, a place or a field": {
			text: "## Bugs\n\n### B1 - fixed prices are rounded twice - verified\n- ids: a-1\n\n" +
				"### B2 - `/shop:sell` skips a check - reported\n- ids: a-2\n\n" +
				"## Phases\n\n- **a-4** - low stock is not shown\n  severity: high\n  target: show it\n" +
				"- **a-5, a-6** (B2) - size of a hold is written twice\n  severity: low\n  target: one\n",
			bugs: "2", findings: "3",
			want: []string{
				"B1|a-1|verified||fixed prices are rounded twice", "B2|a-2|reported||`/shop:sell` skips a check",
				"|a-4||high|low stock is not shown", "B2|a-5 a-6||low|size of a hold is written twice = B2",
			},
		},
		"a bullet beside a bold finding is one of its own": {
			text: "## Bugs\n\n**B1. one** - verified\n- `a.go:1`: x\n- B2 - reported - two\n\n" +
				"## Phases\n\n**ui-1** - severity: low\n- target: x\n- ui-9 must land first\n- ui-2 - low\n  target: y\n",
			bugs: "2", findings: "4",
			want: []string{"B1||verified||one", "B2||reported||two", "|ui-1||low|x", "|ui-2||low|y"},
		},
		"nothing found": {
			text: "## Verdict\n\nClean.\n\n## Bugs - none\n\n## Phases - none\n",
			bugs: "0", findings: "0",
		},
		"clusters in no known shape leave only the bugs counted": {
			text: "## Bugs\n\n- **a-1** (low, verified) - one\n\n## Phases\n\n**Theme A - docs** (minor)\n- docs-1, docs-2.\n- severity: low.\n- where:\n  - `a.md:1`: stale.\n",
			bugs: "1", findings: "?",
			want: []string{"|a-1|verified|low|one"},
		},
		"several bugs on one line are not one finding": {
			text: "## Bugs - none\n\n## Phases\n\n- a-1 (B1), a-2 (B2) - low - small\n  target: x\n- a-3, a-4 (B3), a-5 - low\n  target: y\n",
			bugs: "0", findings: "?",
		},
		"a bug in no known shape is never left out of a count": {
			text: "## Bugs\n\n- **a-1** (low, verified) - one\n- something else is wrong\n\n## Phases - none\n",
			bugs: "?", findings: "?",
			want: []string{"|a-1|verified|low|one"},
		},
		"a heading with nothing under it that reads": {
			text: "## Bugs\n\n### The clock is wrong\n\nIt runs late.\n\n## Phases - none\n",
			bugs: "?", findings: "?",
		},
		"a fence holds no heading": {
			text: "## Bugs\n\n### B1 - one - verified\n\n```\n## Phases\n### B2 - two - verified\n```\n\n## Phases - none\n",
			bugs: "1", findings: "1",
			want: []string{"B1||verified||one"},
		},
		"no section it knows": {text: "just words\n\n- a-1 - low\n", bugs: "?", findings: "?"},
		"empty":               {bugs: "?", findings: "?"},
	} {
		t.Run(name, func(t *testing.T) {
			r := auditreport.Parse(tc.text)

			if got := r.Text(); got != tc.text {
				t.Errorf("the blocks join into %q, want the report as it was", got)
			}

			if b, f := count(r.Bugs), count(r.Findings); b != tc.bugs || f != tc.findings {
				t.Errorf("counts %s bugs, %s findings, want %s and %s", b, f, tc.bugs, tc.findings)
			}

			if got, want := strings.Join(rows(r), "\n"), strings.Join(tc.want, "\n"); got != want {
				t.Errorf("findings:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestStepShape holds the step's own example to the parser, so a change to
// one is seen in the other.
func TestStepShape(t *testing.T) {
	step, err := os.ReadFile("../../../steps/audit.md")
	if err != nil {
		t.Fatal(err)
	}

	_, after, ok := strings.Cut(string(step), "   ```markdown\n")
	example, _, closed := strings.Cut(after, "   ```\n")

	if !ok || !closed {
		t.Fatal("steps/audit.md has no markdown example of a report")
	}

	r := auditreport.Parse(strings.ReplaceAll("\n"+example, "\n   ", "\n"))
	if count(r.Bugs) != "1" || count(r.Findings) != "2" {
		t.Errorf("the step's example counts %s bugs and %s findings, want 1 and 2", count(r.Bugs), count(r.Findings))
	}

	for _, f := range r.All() {
		if f.Severity == "" || f.Where == "" || len(f.IDs) == 0 || f.Title == "" {
			t.Errorf("a finding of the step's example has a part unread: %+v", f)
		}
	}
}

const linked = "## Bugs\n\n### B1 - one - verified\n- ids: a-1, b-1\n\n### B2 - two - verified\n- ids: b-1\n\n" +
	"## Phases\n\n- **a-1** - x\n  severity: low\n- **c-1** - y\n  severity: low\n\n## Probes - none"

func TestLink(t *testing.T) {
	got, err := auditreport.Link(linked, "AB-7", []string{"B1", "c-1"})
	if err != nil {
		t.Fatal(err)
	}

	if want := linked + "\n\n## Tasks\n\n- AB-7: B1, c-1\n"; got != want {
		t.Fatalf("linked to\n%s\nwant the report with a Tasks section after it", got)
	}

	again, err := auditreport.Link(got, "AB-7", []string{"a-1"})
	if err != nil || again != got {
		t.Errorf("the same tie under the bug's other name changed the report: %v", err)
	}

	more, err := auditreport.Link(got, "AB-T8", []string{"B2"})
	if err != nil || more != got+"- AB-T8: B2\n" {
		t.Errorf("a second task made %q, %v", more, err)
	}

	var tied []string
	for _, f := range auditreport.Parse(more).All() {
		tied = append(tied, f.Name()+"="+strings.Join(f.Tasks, ","))
	}

	if got := strings.Join(tied, " "); got != "B1=AB-7 B2=AB-T8 c-1=AB-7" {
		t.Errorf("ties read back as %s", got)
	}

	for ref, want := range map[string]string{"b-1": "names 2 findings: B1 (one); B2 (two)", "z-1": "has no finding z-1"} {
		if _, err := auditreport.Link(
			linked,
			"AB-7",
			[]string{ref},
		); err == nil ||
			!strings.Contains(err.Error(), want) {
			t.Errorf("Link(%s) = %v, want %q", ref, err, want)
		}
	}
}

func TestTasksOfAnUnknownFinding(t *testing.T) {
	r := auditreport.Parse(linked + "\n\n## Tasks\n\n- AB-7: z-9, c-1\n- not a line\n")

	if f, err := r.Find("c-1"); err != nil || len(f.Tasks) != 1 {
		t.Errorf("c-1 = %+v, %v, want its task beside a name nothing has", f, err)
	}
}

func TestPartsOfAReport(t *testing.T) {
	t.Parallel()

	var got []string
	for _, s := range auditreport.Parse("window: all\n## Verdict\nIt holds.\n## bugs\n## Phases\n## Method\n").Sections {
		got = append(got, s.Title+"="+s.Part)
	}

	if want := "= Verdict=verdict bugs=findings Phases=findings Method="; strings.Join(got, " ") != want {
		t.Errorf("parts = %q, want %q", strings.Join(got, " "), want)
	}
}
