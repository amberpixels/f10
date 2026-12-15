package taskwrite

import (
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/transient"
)

// RefuseTransient refuses text written for people that names one of t's
// transient tasks (transient.Refuse).
func RefuseTransient(t *target.Target, what string, texts ...string) error {
	return transient.Refuse(t.Effective.IDPrefix, what, texts...)
}
