package task_test

import (
	"strings"
	"testing"

	taskcmd "github.com/amberpixels/f10/cli/internal/command/task"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/testkit"
)

// A bundle whose members were planned one by one reads as every plan, lead
// first. A lead plan that covers the riders reads as itself alone.
func TestBundlePlanDoc(t *testing.T) {
	root := storage.Root(t.TempDir())
	testkit.WriteFile(t, root.Plan("GH-1"), "# one\n")
	testkit.WriteFile(t, root.Plan("GH-2"), "# two\n")

	doc, several, err := taskcmd.BundlePlanDoc(root, testkit.Bundle12)
	if err != nil || !several {
		t.Fatalf("several = %v, %v", several, err)
	}

	one, two := strings.Index(doc, "=== plan GH-1: "+root.Plan("GH-1")), strings.Index(doc, "=== plan GH-2: ")
	if one < 0 || two < one || !strings.Contains(doc, "# two") {
		t.Errorf("doc lacks the plans in order:\n%s", doc)
	}

	testkit.WriteFile(t, root.Plan("GH-1"), "# one\n\nBundle: GH-1+GH-2\n")

	if _, several, _ := taskcmd.BundlePlanDoc(root, testkit.Bundle12); several {
		t.Error("a lead plan with Bundle: read as several plans")
	}
}
