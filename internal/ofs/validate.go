package ofs

import (
	"fmt"
	"slices"
	"strings"
)

// Issue represents a validation error or warning against OFS v0.2.0 invariants.
type Issue struct {
	Severity string // "error" or "warning"
	Path     string
	Message  string
}

func (i Issue) String() string {
	if i.Path != "" {
		return fmt.Sprintf("[%s] %s: %s", i.Severity, i.Path, i.Message)
	}
	return fmt.Sprintf("[%s] %s", i.Severity, i.Message)
}

// Validate checks OFS v0.2.0 structural and cross-file invariants.
func Validate(b *FactoryBundle) []Issue {
	issues := slices.Clone(b.LoadIssues)
	addErr := func(path, msg string) {
		issues = append(issues, Issue{Severity: "error", Path: path, Message: msg})
	}
	addWarn := func(path, msg string) {
		issues = append(issues, Issue{Severity: "warning", Path: path, Message: msg})
	}

	noExtends := func(path string, extends any) {
		if extends != nil {
			addErr(path, "extends is not supported here; only factory.yaml can extend, from a local directory")
		}
	}

	// 1. factory.yaml required fields
	if b.Factory.SchemaVersion == "" {
		addErr("factory.yaml", "schemaVersion is required (expected \"0.2.0\")")
	} else if !strings.HasPrefix(b.Factory.SchemaVersion, "0.2") {
		addWarn("factory.yaml", fmt.Sprintf("schemaVersion %q differs from OFS v0.2.0", b.Factory.SchemaVersion))
	}
	if strings.TrimSpace(b.Factory.Name) == "" {
		addErr("factory.yaml", "name is required")
	}
	if len(b.Factory.Repositories) == 0 {
		addErr("factory.yaml", "repositories must declare at least one repository")
	}

	// 2. Exactly one foreman worker (OFS §5.2) when workers are defined
	foremen := 0
	for slug, w := range b.Workers {
		if w.WorkerRole == "foreman" {
			foremen++
		}
		noExtends(fmt.Sprintf("workers/%s/worker.md", slug), w.Extends)
		if w.Runner != "" && b.Runners[w.Runner] == nil {
			addErr(fmt.Sprintf("workers/%s/worker.md", slug), fmt.Sprintf("unknown runner %q", w.Runner))
		}
		if w.Model != "" && w.Harness != nil {
			addErr(fmt.Sprintf("workers/%s/worker.md", slug), "model and harness are mutually exclusive per OFS §5.2")
		}
	}
	if len(b.Workers) > 0 && foremen != 1 {
		addErr("workers/", fmt.Sprintf("expected exactly 1 worker with workerRole: foreman, found %d", foremen))
	}

	// 3. Blueprint stage & worker references (OFS §5.3)
	if bp := b.Factory.Blueprint; bp != nil {
		if bp.Worker != "" && b.Workers[bp.Worker] == nil {
			addErr("factory.yaml", fmt.Sprintf("blueprint.worker %q not found in workers/", bp.Worker))
		}
		validateStart("blueprint", bp.Start, bp.Stages, addErr)
		if bp.Extends != nil {
			addErr("factory.yaml", "blueprint.extends is not supported")
		}
		validateStages(b, bp.Stages, addErr)
	}

	// 4. Automations references & trigger invariants (OFS §5.4)
	for slug, a := range b.Automations {
		p := fmt.Sprintf("automations/%s/automation.md", slug)
		noExtends(p, a.Extends)
		if a.Worker != "" && b.Workers[a.Worker] == nil {
			addErr(p, fmt.Sprintf("unknown worker %q", a.Worker))
		}
		if a.Runner != "" && b.Runners[a.Runner] == nil {
			addErr(p, fmt.Sprintf("unknown runner %q", a.Runner))
		}
		if a.Stage != "" {
			if a.Worker != "" || a.Model != "" || a.Harness != nil || a.Runner != "" || a.Secrets != nil || a.MCPServers != nil || a.RequiredRepos != nil {
				addErr(p, "an automation with a stage cannot set worker, model, harness, runner, secrets, mcpServers or requiredRepos (OFS §5.4)")
			}
			st, _ := b.Factory.Blueprint.Stage(a.Stage)
			if st == nil && b.Stages[a.Stage] == nil {
				addErr(p, fmt.Sprintf("unknown stage %q", a.Stage))
			}
		}
		if len(a.Triggers) == 0 {
			addWarn(p, "automation declares no triggers; will compile to workflow_dispatch only")
		}
		for idx, t := range a.Triggers {
			if t.Provider == "" || t.Event == "" {
				addErr(p, fmt.Sprintf("triggers[%d] requires both provider and event", idx))
			}
			if t.Provider == "schedule" && t.Event == "cron_fired" {
				if t.Schedule == nil || strings.TrimSpace(t.Schedule.Cron) == "" {
					addErr(p, fmt.Sprintf("triggers[%d] schedule/cron_fired requires schedule.cron", idx))
				}
			}
		}
	}

	for slug, r := range b.Runners {
		noExtends(fmt.Sprintf("runners/%s.yaml", slug), r.Extends)
	}

	// 5. Webhooks required fields (OFS §5.6)
	for slug, wh := range b.Webhooks {
		if strings.TrimSpace(wh.SecretName) == "" {
			addErr(fmt.Sprintf("webhooks/%s.yaml", slug), "secretName is required")
		}
	}

	// 6. Scorers required fields & references (OFS §5.7)
	for slug, sc := range b.Scorers {
		p := fmt.Sprintf("scorers/%s/scorer.md", slug)
		if strings.TrimSpace(sc.Name) == "" {
			addErr(p, "name is required")
		}
		noExtends(p, sc.Extends)
		validateScorer(b, sc, func(msg string) { addErr(p, msg) })
		if sc.Runner != "" && b.Runners[sc.Runner] == nil {
			addErr(p, fmt.Sprintf("unknown runner %q", sc.Runner))
		}
		for _, w := range sc.Workers {
			if b.Workers[w] == nil {
				addErr(p, fmt.Sprintf("unknown worker %q in scorer.workers", w))
			}
		}
	}

	return issues
}

// validateScorer checks a scorer's target and labels.
func validateScorer(b *FactoryBundle, sc *Scorer, addErr func(msg string)) {
	targets := 0
	for _, set := range []bool{len(sc.Workers) > 0, len(sc.Stages) > 0, sc.ScopeMode != ""} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		addErr("set exactly one of workers, stages, or scopeMode: task")
	}
	for _, name := range sc.Stages {
		if st, _ := b.Factory.Blueprint.Stage(name); st == nil {
			addErr(fmt.Sprintf("unknown stage %q in scorer.stages", name))
		}
	}
	if sc.PassingScore == nil {
		addErr("passingScore is required")
		return
	}
	if len(sc.Labels) < 2 {
		addErr("labels needs at least 2 entries")
		return
	}
	seen := map[string]bool{}
	pass, fail := false, false
	for _, l := range sc.Labels {
		if seen[l.Value] {
			addErr(fmt.Sprintf("label %q is used more than once", l.Value))
		}
		seen[l.Value] = true
		pass = pass || l.Score >= *sc.PassingScore
		fail = fail || l.Score < *sc.PassingScore
	}
	if !pass || !fail {
		addErr("labels needs one score at or above passingScore and one below passingScore")
	}
}

// validateStart checks that a scope starts at one of its own stages.
func validateStart(at string, start *BlueprintStart, stages map[string]*BlueprintStage, addErr func(path, msg string)) {
	if start == nil {
		return
	}
	for _, edge := range start.To {
		if stages[edge.Stage] == nil {
			addErr("factory.yaml", fmt.Sprintf("%s: start.to %q is not one of its stages", at, edge.Stage))
		}
	}
}

// validateStages checks stage references. Transitions target a sibling stage or "end".
func validateStages(b *FactoryBundle, stages map[string]*BlueprintStage, addErr func(path, msg string)) {
	for name, st := range stages {
		if st == nil {
			continue
		}
		at := "blueprint stage " + name
		if st.Extends != nil {
			addErr("factory.yaml", at+": extends is not supported")
		}
		if st.Worker != "" && b.Workers[st.Worker] == nil {
			addErr("factory.yaml", fmt.Sprintf("%s: worker %q not found in workers/", at, st.Worker))
		}
		for _, edge := range st.To {
			if edge.Stage != "end" && stages[edge.Stage] == nil {
				addErr("factory.yaml", fmt.Sprintf("%s: transition to unknown stage %q", at, edge.Stage))
			}
		}
		validateStart(at, st.Start, st.Stages, addErr)
		validateStages(b, st.Stages, addErr)
	}
}

// HasErrors returns true if any issue has severity "error".
func HasErrors(issues []Issue) bool {
	for _, i := range issues {
		if i.Severity == "error" {
			return true
		}
	}
	return false
}
