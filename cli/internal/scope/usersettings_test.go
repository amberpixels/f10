package scope_test

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/scope"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// One wrong entry is said in the words of the run that would use it, and
// leaves the rest of the file standing.
func TestBoardSettings(t *testing.T) {
	home := testkit.IsolateEnv(t)
	t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))
	testkit.WriteUserFile(
		t,
		home,
		scope.BoardConfigFile,
		"---\ngroups:\n  work: [relative/path]\n  infra: [github.com/acme/infra]\n"+
			"repos:\n  - nonsense\n  - {repo: github.com/acme/widgets, prefix: WID}\n"+
			"people:\n  - {name: ann, tracker: Ann Lee, emails: [ann@acme.example]}\n---\n",
	)

	list, problems := scope.BoardSettings()

	got := map[string]string{}
	for _, f := range list {
		got[f.Key] = f.Value
	}

	want := map[string]string{
		"groups.work": "relative/path", "groups.infra": "github.com/acme/infra",
		"repos":  "nonsense, github.com/acme/widgets (prefix WID)",
		"people": "ann (tracker Ann Lee, ann@acme.example)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %v, want %v", got, want)
	}

	_, cli := scope.ReadGroups(scope.BoardConfigFile, []string{"work"})
	if len(problems) != 2 || cli == nil || problems[0] != cli.Error() ||
		!strings.Contains(problems[1], `repos: "nonsense" is not a repository`) {
		t.Errorf("problems = %q, want the group's %v and the repository's", problems, cli)
	}

	testkit.WriteUserFile(t, home, scope.BoardConfigFile, "---\nnope: 1\n---\n")

	if list, problems := scope.BoardSettings(); len(list) != 0 || len(problems) != 1 ||
		!strings.Contains(problems[0], "nope") {
		t.Errorf("an unknown key = %v %q", list, problems)
	}
}

func TestStandupSettings(t *testing.T) {
	home := testkit.IsolateEnv(t)
	t.Setenv(storage.UserDirEnv, filepath.Join(home, ".f10"))

	if list, _ := scope.StandupSettings(); len(list) != 1 || list[0].Value != "mon, tue, wed, thu, fri" ||
		list[0].Origin.Declared() {
		t.Errorf("no file = %+v, want the default working days", list)
	}

	testkit.WriteUserFile(
		t,
		home,
		scope.StandupConfigFile,
		"---\nworkdays: [sun, Mon]\ngroups:\n  oss: [github.com/acme/oss]\n---\n",
	)

	list, problems := scope.StandupSettings()
	if len(problems) > 0 || !slices.ContainsFunc(list, func(f facts.Fact) bool {
		return f.Key == "workdays" && f.Value == "mon, sun" && f.Origin.ByUser()
	}) {
		t.Errorf("settings = %+v %q", list, problems)
	}
}
