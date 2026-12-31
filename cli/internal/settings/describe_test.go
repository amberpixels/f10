package settings_test

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/atlas"
	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/remote"
)

// undescribed walks t's yaml keys and returns those with no description. A
// key described itself covers what is under it.
func undescribed(file string, t reflect.Type, prefix string) []string {
	var out []string

	tag := "yaml"
	if file == facts.UserRemoteFile {
		tag = "json"
	}

	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get(tag), ",")
		if name == "" || name == "-" {
			continue
		}

		key := prefix + name

		if a, ok := facts.Describe(file, key); ok && a.What != "" && a.Label != "" && a.Kind != nil {
			continue
		}

		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}

		if ft.Kind() == reflect.Struct {
			out = append(out, undescribed(file, ft, key+".")...)
		} else {
			out = append(out, key)
		}
	}

	return out
}

// A new key needs an entry in the schema before it can ship, and that entry
// is where somebody decides whether another device may read it.
func TestEverySettingIsDescribed(t *testing.T) {
	t.Parallel()

	for file, typ := range map[string]reflect.Type{
		"":                   reflect.TypeFor[facts.Declared](),
		facts.UserInboxFile:  reflect.TypeFor[facts.UserInbox](),
		facts.UserAtlasFile:  reflect.TypeFor[atlas.Declared](),
		facts.UserRemoteFile: reflect.TypeFor[remote.Config](),
	} {
		if bad := undescribed(file, typ, ""); len(bad) > 0 {
			t.Errorf("%s: no entry in facts/schema.go for %v", file, bad)
		}
	}
}

var docKey = regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\|")

func TestDocumentedKeysAreDescribed(t *testing.T) {
	t.Parallel()

	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "project-setup.md"))
	if err != nil {
		t.Fatal(err)
	}

	_, table, ok := strings.Cut(string(doc), "| frontmatter key |")
	if !ok {
		t.Fatal("the frontmatter table moved")
	}

	table, _, _ = strings.Cut(table, "\n\n")
	declared := map[string]reflect.Type{}

	for f := range reflect.TypeFor[facts.Declared]().Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		declared[name] = f.Type
	}

	keys := docKey.FindAllStringSubmatch(table, -1)
	if len(keys) < 20 {
		t.Fatalf("read %d keys from the table", len(keys))
	}

	for _, m := range keys {
		if declared[m[1]] == nil {
			t.Errorf("the docs list %s, which project.md does not take", m[1])
		}
	}
}

func TestDescribeFindsTheNearestEntry(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		file, key, family string
		ok, shared        bool
	}{
		{"", "paces.fast.review", "paces", true, true},
		{"", "tracker.dir", "tracker.dir", true, false},
		{"", "web_finish", "web_finish", true, true},
		{"", "verify", "verify", true, false},
		{"", "nobody_wrote_this", "", false, false},
		{facts.UserBoardFile, "groups.work", "groups", true, false},
		{facts.UserInboxFile, "reports", "reports", true, true},
		{"", "notify", "", false, false},
	} {
		a, ok := facts.Describe(c.file, c.key)
		if ok != c.ok || a.Key != c.family || a.Shared != c.shared {
			t.Errorf("Describe(%q, %q) = %+v %v", c.file, c.key, a, ok)
		}
	}
}
