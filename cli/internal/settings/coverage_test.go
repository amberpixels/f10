package settings_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/amberpixels/k1/reflectish"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/settings"
)

// The config view copies Effective field by field, so a field added there
// fails here until the view shows it or this list says the view folds it
// into its own shape.
func TestConfigViewCoversEffective(t *testing.T) {
	folded := []string{
		"agentsOrigin",        // each agents entry carries its own origin
		"pacesOrigin",         // each paces entry carries its own origin
		"paceOrigin",          // the pace entry carries its origin
		"ceilingOrigin",       // each ceiling entry carries its own origin
		"ceilingExcept",       // the ceiling's last entry
		"ceilingExceptOrigin", // the ceiling's last entry's origin
	}

	shown := reflectish.JSONFields(reflect.TypeFor[settings.View]())

	for key := range reflectish.JSONFields(reflect.TypeFor[facts.Effective]()) {
		if _, ok := shown[key]; !ok && !slices.Contains(folded, key) {
			t.Errorf("f10 config --json lacks Effective's %q", key)
		}
	}
}
