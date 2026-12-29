package api

import (
	"context"
	"testing"

	"github.com/amberpixels/f10/cli/internal/facts"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/services"
	"github.com/amberpixels/f10/cli/internal/target"
)

// A project with no service is as it was: its list and its task pages read
// no checkout, since both are asked on every live event.
func TestAProjectWithNoServiceReadsNoCheckout(t *testing.T) {
	t.Parallel()

	main := t.TempDir()
	declared := []facts.Service(nil)

	src := &serviceSources{
		t:    &target.Target{Dir: main, Effective: &facts.Effective{}},
		main: main,
		sup:  services.Supervisor{Reg: services.Registry{Dir: t.TempDir()}},
		checkouts: func() []services.Checkout {
			t.Error("the checkouts were read")

			return nil
		},
		declaredIn: func(context.Context, string) ([]facts.Service, error) { return declared, nil },
		refs:       func([]string) map[string]ledger.TaskRef { return nil },
	}

	if !src.quiet(t.Context()) {
		t.Error("a project with no service and no run is not quiet")
	}

	list, err := src.list(t.Context(), "")
	if err != nil || len(list.GetDeclared())+len(list.GetRuns())+len(list.GetShared())+len(list.GetOutside()) != 0 {
		t.Errorf("list = %v, %v", list, err)
	}

	// one declared service ends the quiet, and so does one run
	declared = []facts.Service{{Name: "web", Command: "bin/dev"}}
	if src.quiet(t.Context()) {
		t.Error("a project that declares a service is quiet")
	}

	declared = nil

	if err := src.sup.Reg.Save(services.Spec{ID: "a", Service: "web", Task: "DM-1"}); err != nil {
		t.Fatal(err)
	}

	if src.quiet(t.Context()) {
		t.Error("a project with a run is quiet")
	}
}
