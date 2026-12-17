package ledger

import (
	"reflect"
	"testing"

	"github.com/amberpixels/k1/reflectish"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/amberpixels/f10/cli/internal/observe"
)

// sameShape reports a Go value of typ that the field stores unchanged.
func sameShape(typ reflect.Type, fd protoreflect.FieldDescriptor) bool {
	kind := map[reflect.Kind]protoreflect.Kind{
		reflect.String: protoreflect.StringKind,
		reflect.Bool:   protoreflect.BoolKind,
		reflect.Int:    protoreflect.Int32Kind,
	}

	if typ.Kind() == reflect.Slice {
		return fd.IsList() && kind[typ.Elem().Kind()] == fd.Kind()
	}

	return !fd.IsList() && !fd.IsMap() && kind[typ.Kind()] == fd.Kind()
}

// An observed kind's payload carries every field of its observation but its
// embedded structs' (Meta, RunContext), by the same key and type: a field the
// hook adds reaches the ledger. Embedded fields are promoted, an Index longer than one.
func TestObservedPayloadsMatchTheirObservations(t *testing.T) {
	for obs, kind := range map[reflect.Type]string{
		reflect.TypeFor[observe.SkillStarted]():   RunStarted,
		reflect.TypeFor[observe.StepStarted]():    StepEntered,
		reflect.TypeFor[observe.SessionStopped](): SessionStopped,
		reflect.TypeFor[observe.IssueCreated]():   TaskCaptured,
		reflect.TypeFor[observe.PRCreated]():      PROpened,
		reflect.TypeFor[observe.Committed]():      Committed,
		reflect.TypeFor[observe.Pushed]():         Pushed,
		reflect.TypeFor[observe.WaitStarted]():    WaitStarted,
		reflect.TypeFor[observe.WaitEnded]():      WaitEnded,
		reflect.TypeFor[observe.PlanWritten]():    PlanSaved,
		reflect.TypeFor[observe.PlanArchived]():   PlanSuperseded,
		reflect.TypeFor[observe.SpikeWritten]():   SpikeSaved,
	} {
		vs := kinds[kind]
		payload := vs[len(vs)-1].typ.Descriptor().Fields()

		for name, f := range reflectish.JSONFields(obs) {
			if len(f.Index) > 1 {
				continue
			}

			if fd := payload.ByName(protoreflect.Name(name)); fd == nil || !sameShape(f.Type, fd) {
				t.Errorf("%s.%s (%s) is not in %s's payload", obs.Name(), name, f.Type, kind)
			}
		}
	}
}
