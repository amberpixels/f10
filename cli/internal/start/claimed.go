package start

import (
	"os"

	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/drivectl"
	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// AnyEdition is the start flag that goes on in a repo another edition
// claims. It is the client's alone and never reaches the batch's record.
const AnyEdition = "--any-edition"

// ClaimedStart refuses a start in a repo whose project.md names another
// edition than running, with exit 3, which the start skill asks about. The
// daemon's own child (--foreground, --resume) is never refused, because the
// start a person typed was the gate and nobody could answer the child.
func ClaimedStart(t *target.Target, running edition.Edition, a drivectl.DriveArgs) error {
	if a.Fore || a.Resume > 0 || os.Getenv(daemon.ResumeEnv) != "" || t == nil || t.Effective == nil {
		return nil
	}

	claim, differs := edition.Claim(t.Effective.Edition, running)
	if !differs {
		return nil
	}

	return ui.Refuse(ui.ExitDeclined,
		"use "+claim.Skill("start")+", or rerun with "+AnyEdition+" to go on with "+running.Name(),
		"this repo uses the %s edition, and this is %s", claim.Name(), running.Name())
}
