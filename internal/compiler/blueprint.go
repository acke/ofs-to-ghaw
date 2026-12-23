package compiler

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

// followsBlueprint reports whether an automation without a stage runs the blueprint. The
// blueprint's worker drives it, so an automation for another worker does not (OFS §5.3).
func followsBlueprint(b *ofs.FactoryBundle, eff *ofs.EffectiveConfig) bool {
	bp := b.Factory.Blueprint
	if bp == nil || len(bp.Stages) == 0 {
		return false
	}
	driver := b.Workers[bp.Worker]
	if driver == nil {
		driver = b.Foreman()
	}
	return eff.Worker == driver
}

// stagesHaveHooks reports whether hooks apply to the worker of any stage this automation runs.
func stagesHaveHooks(b *ofs.FactoryBundle, a *ofs.Automation, eff *ofs.EffectiveConfig) bool {
	var hooked func(stages map[string]*ofs.BlueprintStage) bool
	hooked = func(stages map[string]*ofs.BlueprintStage) bool {
		for _, st := range stages {
			if st == nil {
				continue
			}
			if st.Worker != "" && len(b.ResolveAutomation(&ofs.Automation{Worker: st.Worker}).Hooks) > 0 || hooked(st.Stages) {
				return true
			}
		}
		return false
	}
	if a.Stage != "" {
		st, _ := b.Factory.Blueprint.Stage(a.Stage)
		return st != nil && hooked(st.Stages)
	}
	return followsBlueprint(b, eff) && hooked(b.Factory.Blueprint.Stages)
}

// blueprintLimits warns about blueprint semantics that prompt text cannot provide.
func blueprintLimits(b *ofs.FactoryBundle, a *ofs.Automation, eff *ofs.EffectiveConfig) []Diagnostic {
	var gates, workers []string
	var visit func(name string, st *ofs.BlueprintStage)
	visit = func(name string, st *ofs.BlueprintStage) {
		if st == nil {
			return
		}
		for _, gate := range slices.Sorted(maps.Keys(st.Gates)) {
			gates = append(gates, name+"/"+gate)
		}
		if st.Worker != "" && (eff.Worker == nil || st.Worker != eff.Worker.Slug) {
			workers = append(workers, fmt.Sprintf("%s (%s)", name, st.Worker))
		}
		for _, child := range slices.Sorted(maps.Keys(st.Stages)) {
			visit(child, st.Stages[child])
		}
	}
	if a.Stage != "" {
		st, _ := b.Factory.Blueprint.Stage(a.Stage)
		visit(a.Stage, st)
	} else if followsBlueprint(b, eff) {
		for _, name := range slices.Sorted(maps.Keys(b.Factory.Blueprint.Stages)) {
			visit(name, b.Factory.Blueprint.Stages[name])
		}
	}

	var diags []Diagnostic
	warn := func(msg string) {
		diags = append(diags, Diagnostic{Level: "warning", Source: a.Slug, Message: msg})
	}
	if len(gates) > 0 {
		warn(fmt.Sprintf("gates (%s) are only prompt text: nothing stops the agent from continuing without approval. x-gh-aw.split-stages: true enforces them", strings.Join(gates, ", ")))
	}
	if len(workers) > 0 {
		warn(fmt.Sprintf("one agent runs every stage, so these stages do not use their own worker's model, skills or permissions: %s", strings.Join(workers, ", ")))
	}
	return diags
}

// describeStart says where a scope begins. The first condition that holds wins.
func describeStart(start *ofs.BlueprintStart) string {
	parts := make([]string, 0, len(start.To))
	for _, edge := range start.To {
		part := "Start at `" + edge.Stage + "`"
		if when := strings.TrimSpace(edge.When); when != "" {
			part += " when " + when
		}
		parts = append(parts, strings.TrimSuffix(part, ".")+".")
	}
	return strings.Join(parts, " Otherwise: ")
}

func renderBlueprint(sb *strings.Builder, b *ofs.FactoryBundle) {
	bp := b.Factory.Blueprint
	sb.WriteString("## Blueprint workflow\n\n")
	if bp.Start != nil {
		sb.WriteString(describeStart(bp.Start) + " Follow transitions in order.\n\n")
	}
	for _, name := range slices.Sorted(maps.Keys(bp.Stages)) {
		renderStage(sb, b, name, true)
	}
}

// renderStage writes a stage, the stages nested in it, and its stages/<name>.md text.
// routing includes its gates and transitions.
func renderStage(sb *strings.Builder, b *ofs.FactoryBundle, name string, routing bool) {
	fmt.Fprintf(sb, "### Stage: %s\n\n", name)
	st, _ := b.Factory.Blueprint.Stage(name)
	if st == nil {
		st = &ofs.BlueprintStage{}
	}
	item := func(label, text string) {
		if text = strings.TrimSpace(text); text != "" {
			fmt.Fprintf(sb, "- **%s**: %s\n", label, text)
		}
	}
	item("Inputs", st.Inputs)
	item("Outputs", st.Outputs)
	if st.Prompt.File == "" {
		item("Instructions", st.Prompt.Text)
	}
	for _, name := range slices.Sorted(maps.Keys(st.Gates)) {
		if g := st.Gates[name]; g != nil && routing {
			when := "always"
			if w := strings.TrimSpace(g.When); w != "" {
				when = "when " + w
			}
			item("Human gate `"+name+"`", fmt.Sprintf("%s, stop and ask a human: %s Expected answer: %s", when, strings.TrimSpace(g.Prompt), strings.TrimSpace(g.Outputs)))
		}
	}
	for _, edge := range st.To {
		if !routing {
			break
		}
		if edge.When == "" {
			item("Next", "`"+edge.Stage+"`")
		} else {
			item("Transition to `"+edge.Stage+"`", edge.When)
		}
	}
	if len(st.Stages) > 0 && st.Start != nil {
		item("Contains", fmt.Sprintf("the stages %s. %s", strings.Join(slices.Sorted(maps.Keys(st.Stages)), ", "), describeStart(st.Start)))
	}
	sb.WriteString("\n")

	text := st.Prompt.Text
	if st.Prompt.File == "" {
		text = ""
		if sf := b.Stages[name]; sf != nil {
			text = sf.Body
		}
	}
	if text != "" {
		sb.WriteString(text + "\n\n")
	}
	for _, child := range slices.Sorted(maps.Keys(st.Stages)) {
		renderStage(sb, b, child, routing)
	}
}
