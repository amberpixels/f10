package hostops_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/hostops"
	"github.com/amberpixels/f10/cli/internal/shell"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

const (
	viewSeven = "gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees"
	addLarge  = "gh issue edit 7 --add-label size: large"
	newLarge  = "gh label create size: large --description How big the task is, not how long it takes"
)

func sizedHost(own bool) hostops.Host {
	h := hostops.NewHost("gh", "")
	h.Sizes, h.OwnSizes = facts.DefaultSizeLabels(), own

	return h
}

func TestSetSizeReplacesTheOtherSizesLabels(t *testing.T) {
	f := testkit.NewFakes(t)
	f.Script(viewSeven, `{"number":7,"labels":[{"name":"bug"},{"name":"Size: Small"},{"name":"size: medium"}]}`)

	edit := addLarge + " --remove-label Size: Small --remove-label size: medium"
	f.Script(edit, "")

	if err := sizedHost(false).SetSize(t.Context(), "7", "large"); err != nil || !f.Called(edit) {
		t.Errorf("err = %v, edited = %v", err, f.Called(edit))
	}
}

// A label f10 chose is created when the repository lacks it. One the project
// named is not, and the size is then refused.
func TestSetSizeCreatesOnlyItsOwnLabel(t *testing.T) {
	for _, own := range []bool{false, true} {
		f := testkit.NewFakes(t)
		f.Script(viewSeven, `{"number":7}`)
		f.Answers[addLarge] = []shell.Result{{Code: 1, Stderr: "'size: large' not found"}, {}}
		f.Script(newLarge, "")

		err := sizedHost(own).SetSize(t.Context(), "7", "large")
		if (err != nil) != own || f.Called(newLarge) == own {
			t.Errorf("own labels %v: err = %v, label created = %v", own, err, f.Called(newLarge))
		}
	}
}

func TestSetSizeNeedsALabel(t *testing.T) {
	testkit.NewFakes(t)

	h := sizedHost(true)
	h.Sizes = map[string]string{"s": "small"}

	if err := h.SetSize(t.Context(), "7", "large"); err == nil || !strings.Contains(err.Error(), "no label to large") {
		t.Errorf("err = %v", err)
	}

	h.Sizes = nil
	if err := h.SetSize(t.Context(), "7", "large"); err == nil || !strings.Contains(err.Error(), "keeps sizes off") {
		t.Errorf("err = %v", err)
	}
}

func TestSizeOfTakesTheBiggest(t *testing.T) {
	h := sizedHost(false)

	for want, labels := range map[string][]string{
		"": {"bug"}, "small": {"bug", "size: small"}, "very large": {"SIZE: very large", "size: small"},
	} {
		if got := h.SizeOf(labels); got != want {
			t.Errorf("%v = %q, want %q", labels, got, want)
		}
	}
}

func TestSettleSizes(t *testing.T) {
	var warn bytes.Buffer

	rows := hostops.SettleSizes([]hostops.Row{{Size: "Very-Large"}, {Size: "XL"}, {Size: "XL"}, {}}, &warn)
	if rows[0].Size != "very large" || rows[1].Size != "" || strings.Count(warn.String(), "XL") != 1 {
		t.Errorf("rows = %+v, warned %q", rows, warn.String())
	}
}

// The size lands on the line of facts of every kind of doc, and reads back.
func TestWithSize(t *testing.T) {
	for _, c := range []struct {
		name, doc, want string
		driver          bool
	}{
		{
			"a host's", "# FT-7: A\n\nOPEN · bug · created 2026-12-29 · https://x/7\n\nText\n",
			"# FT-7: A\n\nOPEN · bug · created 2026-12-29 · https://x/7 · size: large\n\nText\n", false,
		},
		{
			"one it had", "# FT-7: A\n\nOPEN · size: small · created 2026-12-29\n\nText\n",
			"# FT-7: A\n\nOPEN · created 2026-12-29 · size: large\n\nText\n", false,
		},
		{
			"labels that start with a size", "# FT-7: A\n\nOPEN · size: medium, zeta · created 2026-12-29\n\nText\n",
			"# FT-7: A\n\nOPEN · size: medium, zeta · created 2026-12-29 · size: large\n\nText\n", false,
		},
		{"no line", "# A-7: A\n\nhttps://x/7\n\nText\n", "# A-7: A\n\nhttps://x/7\n\nsize: large\n\nText\n", true},
		{
			"a driver's properties", "# A-7: A\n\nStatus: Todo\nOwner: ann\n\nText\n",
			"# A-7: A\n\nsize: large\n\nStatus: Todo\nOwner: ann\n\nText\n", true,
		},
	} {
		got := hostops.WithSize(c.doc, "large", c.driver)
		if got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.name, got, c.want)
		}

		h := hostops.ReadHeader(got, c.driver)
		if h.Size != "large" || h.Text != "Text" {
			t.Errorf("%s reads back as size %q, text %q", c.name, h.Size, h.Text)
		}
	}
}

// A size label is said once, as the size, beside the labels that are none.
func TestIssueDocSaysTheSizeOnce(t *testing.T) {
	for labels, want := range map[string]string{
		`[{"name":"size: medium"}]`:                 "OPEN · size: medium · https://x/7",
		`[{"name":"size: medium"},{"name":"zeta"}]`: "OPEN · zeta · size: medium · https://x/7",
	} {
		f := testkit.NewFakes(t)
		f.Script("gh issue view 7 --json number,title,state,labels,createdAt,url,body,assignees,comments",
			`{"number":7,"title":"A","state":"OPEN","url":"https://x/7","labels":`+labels+`}`)

		doc, _, err := sizedHost(false).IssueDoc(t.Context(), "FT-7", "7", facts.StaleAfter{}, nil)
		if err != nil || !strings.Contains(doc, want) {
			t.Errorf("doc = %q, %v; want %q", doc, err, want)
		}
	}
}
