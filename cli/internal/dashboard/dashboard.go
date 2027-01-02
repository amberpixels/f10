// Package dashboard is what a project declares about how f10 web looks: a
// theme, the blocks of each page, and a page's own template. The frontmatter
// reads the declaration, and the API serves what Resolve makes of it.
package dashboard

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Dir is the directory of a project's web files, inside each
// instructions directory.
const Dir = "web"

// Decl is the frontmatter's web key, as one layer wrote it.
type Decl struct {
	Theme ThemeDecl           `json:"theme,omitzero"  yaml:"theme,omitempty"`
	Pages map[string]PageDecl `json:"pages,omitempty" yaml:"pages,omitempty"`
}

// ThemeDecl is the look: colours by token for the light and the dark
// scheme, a local font file per role, and a local logo.
type ThemeDecl struct {
	Colors map[string]string `json:"colors,omitempty" yaml:"colors,omitempty"`
	Dark   map[string]string `json:"dark,omitempty"   yaml:"dark,omitempty"`
	Fonts  map[string]string `json:"fonts,omitempty"  yaml:"fonts,omitempty"`
	Logo   string            `json:"logo,omitempty"   yaml:"logo,omitempty"`
}

// PageDecl is one page: the blocks it shows in order, and the HTML file
// that replaces it.
type PageDecl struct {
	Blocks   []string `json:"blocks,omitempty"   yaml:"blocks,omitempty"`
	Template string   `json:"template,omitempty" yaml:"template,omitempty"`
}

// Tokens are the colours the client's stylesheet draws everything from, in the
// design's order.
var Tokens = []string{
	"frame", "frame-text", "bg", "surface", "stripe", "raised", "text", "muted", "line", "line-strong",
	"accent", "accent-text", "agent", "ok", "warn", "bad", "merged", "focus",
}

// FontRoles are the places a font goes.
var FontRoles = []string{"body", "heading", "mono"}

// A PageSpec is a page a project can shape: the blocks it can show, the
// ones it shows undeclared, and whether a template can replace it.
type PageSpec struct {
	Name     string
	Blocks   []string
	Default  []string
	Template bool
	// Gone are blocks a project may still name and no page draws. A name
	// f10 does not know stops its commands in the project, so a block that
	// goes away stays known here
	Gone []string
}

// nowPage is the page of Now, and oldNowPage its older name, which a project's
// layout may still use.
const (
	nowPage    = "now"
	oldNowPage = "day"
)

// Pages is every page a project can shape. Only Now takes a template,
// because a template's data is a published shape per page.
var Pages = []PageSpec{
	{Name: "home", Blocks: []string{"mine", "others"}, Default: []string{"mine", "others"}, Gone: []string{"runs"}},
	{
		Name:     nowPage,
		Blocks:   []string{"timeline", "cards", "moved", "candidates", "left_out", "apps", "finished"},
		Default:  []string{"timeline", "cards", "moved", "candidates", "apps", "finished"},
		Template: true,
		Gone:     []string{"runs"},
	},
}

// pageName is a declared page's name as it is kept.
func pageName(name string) string {
	if name == oldNowPage {
		return nowPage
	}

	return name
}

func pageNamed(name string) (PageSpec, bool) {
	name = pageName(name)

	for _, p := range Pages {
		if p.Name == name {
			return p, true
		}
	}

	return PageSpec{}, false
}

func pageNames() string {
	names := make([]string, len(Pages))
	for i, p := range Pages {
		names[i] = p.Name
	}

	return strings.Join(names, ", ")
}

// Check reports what is wrong with the declaration's structure: a token,
// a font role, a page or a block the client does not have. A value or a
// file that is wrong is Resolve's to report, and never stops a load.
func (d Decl) Check() []string {
	var bad []string

	tokens := func(key string, m map[string]string) {
		for _, name := range slices.Sorted(maps.Keys(m)) {
			if !slices.Contains(Tokens, name) {
				bad = append(
					bad,
					fmt.Sprintf("web.theme.%s: %q is not one of %s", key, name, strings.Join(Tokens, ", ")),
				)
			}
		}
	}

	tokens("colors", d.Theme.Colors)
	tokens("dark", d.Theme.Dark)

	for _, role := range slices.Sorted(maps.Keys(d.Theme.Fonts)) {
		if !slices.Contains(FontRoles, role) {
			bad = append(
				bad,
				fmt.Sprintf("web.theme.fonts: %q is not one of %s", role, strings.Join(FontRoles, ", ")),
			)
		}
	}

	_, now := d.Pages[nowPage]
	if _, old := d.Pages[oldNowPage]; now && old {
		bad = append(bad, fmt.Sprintf(
			"web.pages: %q is the older name of %q, so declare one of them", oldNowPage, nowPage))
	}

	for _, name := range slices.Sorted(maps.Keys(d.Pages)) {
		spec, ok := pageNamed(name)
		if !ok {
			bad = append(bad, fmt.Sprintf("web.pages: %q is not one of %s", name, pageNames()))

			continue
		}

		page := d.Pages[name]
		if page.Template != "" && !spec.Template {
			bad = append(bad, fmt.Sprintf("web.pages.%s.template: this page takes no template", name))
		}

		if page.Blocks != nil && len(page.Blocks) == 0 {
			bad = append(
				bad,
				fmt.Sprintf("web.pages.%s.blocks: the list is empty; name a block, or drop the key", name),
			)
		}

		seen := map[string]bool{}

		for _, b := range page.Blocks {
			switch {
			case !slices.Contains(spec.Blocks, b) && !slices.Contains(spec.Gone, b):
				bad = append(bad, fmt.Sprintf("web.pages.%s.blocks: %q is not one of %s",
					name, b, strings.Join(spec.Blocks, ", ")))
			case seen[b]:
				bad = append(bad, fmt.Sprintf("web.pages.%s.blocks: %q is listed twice", name, b))
			}

			seen[b] = true
		}
	}

	return bad
}

// Merge lays d over into key by key, so a later layer that sets one colour
// keeps an earlier layer's others. A page's block list is replaced whole.
// set is told each key d wrote.
func Merge(into *Decl, d Decl, set func(key string)) {
	lay := func(key string, dst *map[string]string, src map[string]string) {
		for k, v := range src {
			if *dst == nil {
				*dst = map[string]string{}
			}

			(*dst)[k] = v

			set("web.theme." + key + "." + k)
		}
	}

	lay("colors", &into.Theme.Colors, d.Theme.Colors)
	lay("dark", &into.Theme.Dark, d.Theme.Dark)
	lay("fonts", &into.Theme.Fonts, d.Theme.Fonts)

	for declared, page := range d.Pages {
		name := pageName(declared)

		if into.Pages == nil {
			into.Pages = map[string]PageDecl{}
		}

		cur := into.Pages[name]

		if page.Blocks != nil {
			cur.Blocks = page.Blocks

			set("web.pages." + name + ".blocks")
		}

		if page.Template != "" {
			cur.Template = page.Template

			set("web.pages." + name + ".template")
		}

		into.Pages[name] = cur
	}
}
