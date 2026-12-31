package scope

import (
	"reflect"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
)

func TestBoardAndStandupKeysAreDescribed(t *testing.T) {
	t.Parallel()

	for file, typ := range map[string]reflect.Type{
		BoardConfigFile: reflect.TypeFor[boardConfig](), StandupConfigFile: reflect.TypeFor[standupConfig](),
	} {
		for f := range typ.Fields() {
			if a, ok := facts.Describe(file, f.Tag.Get("yaml")); !ok || a.What == "" || a.Label == "" || a.Kind == nil {
				t.Errorf("%s: %s has no entry in facts/schema.go", file, f.Tag.Get("yaml"))
			}
		}
	}
}
