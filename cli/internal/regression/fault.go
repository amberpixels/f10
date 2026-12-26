package regression

import "strings"

// Value is one word a fault field takes and what it means, after Orthogonal
// Defect Classification v5.2 (IBM, 2013). The words are stored on the
// ledger, so one is only ever added, never renamed.
type Value struct{ Name, Means string }

// FaultTypes is what was wrong in the code.
var FaultTypes = []Value{
	{"assignment", "a value assigned wrongly or not at all"},
	{"checking", "a missing or wrong check of data or parameters in a condition"},
	{"algorithm", "a wrong or inefficient algorithm or local data structure, fixed with no design change"},
	{"function", "a capability, interface or global structure that needs a design change"},
	{"timing", "a shared resource serialized wrongly or not at all"},
	{"interface", "a wrong exchange between modules, components or functions"},
	{"relationship", "a wrong association between procedures, data structures or objects"},
}

// FaultQualifiers is whether the code was absent, wrong or surplus.
var FaultQualifiers = []Value{
	{"missing", "something that should be there is not"},
	{"incorrect", "something is there and wrong"},
	{"extraneous", "something is there that should not be"},
}

// TriggerGroup is one ODC activity and the triggers that expose a fault in it.
type TriggerGroup struct {
	Name     string
	Triggers []Value
}

// TriggerGroups is every trigger under its activity, so a reader can count
// twenty triggers as four groups. Blocked Test is left out: it says a test
// could not run, not what would have exposed a fault.
var TriggerGroups = []TriggerGroup{
	{"review", []Value{
		{"design-conformance", "comparing the code with its spec or design"},
		{"logic-flow", "following the flow of logic or data"},
		{"backward-compatibility", "knowing how earlier versions behaved"},
		{"lateral-compatibility", "knowing the other systems it talks to"},
		{"concurrency", "thinking about shared resources and locks"},
		{"internal-document", "wrong or inconsistent comments or internal docs"},
		{"language-dependency", "knowing a detail of the language"},
		{"side-effect", "seeing behavior outside the code under review"},
		{"rare-situation", "thinking of an unusual configuration or use"},
	}},
	{"unit-test", []Value{
		{"simple-path", "a test of one branch"},
		{"complex-path", "a test of a combination of branches"},
	}},
	{"function-test", []Value{
		{"test-coverage", "a plain call of one function"},
		{"test-variation", "one function with invalid, extreme or boundary inputs"},
		{"test-sequencing", "functions called in a particular order"},
		{"test-interaction", "two or more bodies of code working together"},
	}},
	{"system-test", []Value{
		{"workload-stress", "running at or near a resource limit"},
		{"recovery-exception", "an exception handler or recovery code running"},
		{"startup-restart", "starting, or restarting after a shutdown or failure"},
		{"hardware-configuration", "a particular hardware setup"},
		{"software-configuration", "a particular software setup"},
	}},
}

// FaultTriggers is every trigger, in group order.
func FaultTriggers() []Value {
	var out []Value
	for _, g := range TriggerGroups {
		out = append(out, g.Triggers...)
	}

	return out
}

// TriggerGroupOf is the activity trigger belongs to, "" for an unknown one.
func TriggerGroupOf(trigger string) string {
	for _, g := range TriggerGroups {
		if Has(g.Triggers, trigger) {
			return g.Name
		}
	}

	return ""
}

// Has reports whether name is one of vs.
func Has(vs []Value, name string) bool {
	for _, v := range vs {
		if v.Name == name {
			return true
		}
	}

	return false
}

// Meanings is vs as `name (what it means)`, for a flag's usage.
func Meanings(vs []Value) string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Name + " (" + v.Means + ")"
	}

	return strings.Join(out, ", ")
}

// TriggerMeanings is the triggers by group, for the flag's usage.
func TriggerMeanings() string {
	out := make([]string, len(TriggerGroups))
	for i, g := range TriggerGroups {
		out[i] = g.Name + ": " + Meanings(g.Triggers)
	}

	return strings.Join(out, "; ")
}
