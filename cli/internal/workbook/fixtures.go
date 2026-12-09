package workbook

import (
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flow"
)

// Fixtures are facts that between them reach every branch a fact settles.
// AllAnchors and the tests build every procedure under them.
func Fixtures() map[string]Facts {
	flows := map[string]flow.Flow{
		"default": flow.Of(strings.Fields("plan judge implement pr review:local cleanup pr finish")),
	}

	return map[string]Facts{
		"github-stealth": {
			Edition: edition.Default, StorageRoot: "/work/app/.f10", TrackerKind: "github", HostIssues: true,
			Verify: "`just lint` / `just test`", Traces: true, ReportBack: true, Debug: true, DebugCostly: "skip",
			Catchup: "rebase", Flows: flows,
			FetchCmd: "`gh issue view <n> --comments`", CreateCmd: "`gh issue create`",
		},
		"driver-public": {
			Edition: edition.Default, StorageRoot: "/work/app/.f10", TrackerKind: "notion", Public: true,
			Verify: "`make test`", Traces: true, ReportBack: true, StaleAfter: true, Debug: true, DebugCostly: "ask",
			Catchup: "merge", Flows: flows, CreateCmd: "the notion skill",
		},
		"bare": {Edition: edition.Default, Debug: false, Flows: map[string]flow.Flow{}},
	}
}

// ArgSets are the arguments that reach every branch the run settles.
func ArgSets() map[string]Args {
	out := map[string]Args{"none": {}}
	for _, k := range Kinds {
		out[k] = Args{Task: "ABC-1", Kind: k}
		out[k+"-driven"] = Args{Task: "ABC-1", Kind: k, Driven: true}
	}

	return out
}
