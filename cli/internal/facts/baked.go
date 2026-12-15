package facts

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// What an edition bakes in is the lowest project layer. A project layer that
// sets a baked key or heading to another value is reported, never merged,
// because a silent override would let one repo drift from its edition.

// bakedRefused are the keys an edition cannot bake, each with its reason.
var bakedRefused = map[string]string{
	"edition":  "it is each repo's own mark",
	"layering": "only a worktree's project.md declares it",
}

// CheckBaked refuses facts no edition may bake: what project.md's frontmatter
// would refuse, a repo's own key, and a flow over a skill the edition cuts,
// which every repo of the edition would fail on. It reports whether they
// declare flows.default, which takes the built-in flow's place in every repo.
func CheckBaked(block []byte, cutSkills []string) (bool, error) {
	d, err := decodeDeclared(block)
	if err != nil {
		return false, err
	}

	bad := d.check()

	if d.Edition != "" {
		bad = append(bad, "edition: "+bakedRefused["edition"])
	}

	if d.Layering != "" {
		bad = append(bad, "layering: "+bakedRefused["layering"])
	}

	for _, name := range slices.Sorted(maps.Keys(d.Flows)) {
		var seen []string

		for _, step := range append([]string{"ship"}, FlowSteps(map[string]Flow{name: d.Flows[name]})...) {
			if slices.Contains(cutSkills, step) && !slices.Contains(seen, step) {
				seen = append(seen, step)
				bad = append(bad, fmt.Sprintf("flows.%s: %s is a skill the edition cuts", name, step))
			}
		}
	}

	if len(bad) > 0 {
		return false, errors.New(strings.Join(bad, "\n"))
	}

	_, bakesDefault := d.Flows["default"]

	return bakesDefault, nil
}

// CheckBakedProject refuses a baked project.md body holding a heading the
// contract does not know, because a typo would bake a section nothing reads.
func CheckBakedProject(body []byte) error {
	_, unknown := parseFile(body, "", "")

	var bad []string
	for _, sec := range unknown {
		bad = append(bad, fmt.Sprintf("%q is not a project.md heading", sec.name))
	}

	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "\n"))
	}

	return nil
}

// contradictions names each key d sets to a value other than the one baked
// holds, at the granularity the layer merge works at. A key restated with
// the same value is not one.
func contradictions(baked, d Declared) []string {
	var out []string

	differ := func(key string, set bool, ours, theirs any) {
		if set && !reflect.DeepEqual(ours, theirs) {
			out = append(out, fmt.Sprintf("%s: %s here, and the edition bakes %s", key, shown(ours), shown(theirs)))
		}
	}

	for _, k := range scalarKeys {
		ours, theirs := *k.field(&d), *k.field(&baked)
		differ(k.key, ours != "" && theirs != "", ours, theirs)
	}

	differ("tracker", !d.Tracker.empty() && !baked.Tracker.empty(), d.Tracker, baked.Tracker)
	differ("flows", d.Flows != nil && baked.Flows != nil, d.Flows, baked.Flows)
	differ("flow_by_area", d.FlowByArea != nil && baked.FlowByArea != nil, d.FlowByArea, baked.FlowByArea)
	differ("untracked", d.Untracked != nil && baked.Untracked != nil, d.Untracked, baked.Untracked)

	ourEnv, theirEnv := cmpOr(d.BatchEnv, d.OldBatchEnv), cmpOr(baked.BatchEnv, baked.OldBatchEnv)
	differ("batch_env", ourEnv != nil && theirEnv != nil, ourEnv, theirEnv)

	differ("review", d.Review != ReviewDecl{} && baked.Review != ReviewDecl{}, d.Review, baked.Review)
	differ("standup", d.Standup.Upkeep != nil && baked.Standup.Upkeep != nil, d.Standup, baked.Standup)
	differ("verify", d.Verify != nil && baked.Verify != nil, d.Verify, baked.Verify)

	for _, key := range slices.Sorted(maps.Keys(d.Agents)) {
		theirs, ok := baked.Agents[key]
		differ("agents."+key, ok, d.Agents[key], theirs)
	}

	for _, name := range slices.Sorted(maps.Keys(d.Paces)) {
		theirs, ok := baked.Paces[name]
		if !ok {
			continue
		}

		for _, key := range slices.Sorted(maps.Keys(d.Paces[name].Steps)) {
			dials, ok := theirs.Steps[key]
			differ("paces."+name+"."+key, ok, d.Paces[name].Steps[key], dials)
		}
	}

	if d.Ceiling != nil && baked.Ceiling != nil {
		for _, key := range slices.Sorted(maps.Keys(d.Ceiling.Pace.Steps)) {
			dials, ok := baked.Ceiling.Pace.Steps[key]
			differ("ceiling."+key, ok, d.Ceiling.Pace.Steps[key], dials)
		}

		differ(
			"ceiling.except",
			d.Ceiling.Except != nil && baked.Ceiling.Except != nil,
			d.Ceiling.Except,
			baked.Ceiling.Except,
		)
	}

	return out
}

// contradictionRemedy closes every contradiction's message.
const contradictionRemedy = "; drop it here, or stop baking it in the edition's manifest"

func cmpOr(a, b []string) []string {
	if a != nil {
		return a
	}

	return b
}

// shown is v on one line, as YAML where it encodes and as Go prints it where
// it does not.
func shown(v any) string {
	var node yaml.Node
	if err := node.Encode(v); err != nil {
		return fmt.Sprintf("%v", v)
	}

	flowStyle(&node)

	out, err := yaml.Marshal(&node)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}

	return strings.TrimSpace(string(out))
}

func flowStyle(n *yaml.Node) {
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		n.Style = yaml.FlowStyle
	}

	for _, c := range n.Content {
		flowStyle(c)
	}
}

// bakedNames are the top-level frontmatter keys and the headings an edition
// layer set, nil when there is none.
func bakedNames(baked *Declared, sections map[string]section) map[string]bool {
	if baked == nil && len(sections) == 0 {
		return nil
	}

	out := map[string]bool{}

	if baked != nil {
		for _, k := range scalarKeys {
			if *k.field(baked) != "" {
				out[k.key] = true
			}
		}

		out["tracker"] = !baked.Tracker.empty()
		out["review"] = baked.Review != ReviewDecl{}
	}

	for name := range sections {
		out[name] = true
	}

	return out
}
