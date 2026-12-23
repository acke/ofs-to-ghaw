package ofs

import (
	"fmt"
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
	var issues []Issue
	addErr := func(path, msg string) {
		issues = append(issues, Issue{Severity: "error", Path: path, Message: msg})
	}
	addWarn := func(path, msg string) {
		issues = append(issues, Issue{Severity: "warning", Path: path, Message: msg})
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
		if bp.Start != nil && bp.Start.To != "" && bp.Stages[bp.Start.To] == nil {
			addErr("factory.yaml", fmt.Sprintf("blueprint.start.to %q not found in blueprint.stages", bp.Start.To))
		}
		if bp.Extends != nil {
			addErr("factory.yaml", "blueprint.extends is not supported")
		}
		validateStages(b, bp.Stages, addErr)
	}

	// 4. Automations references & trigger invariants (OFS §5.4)
	for slug, a := range b.Automations {
		p := fmt.Sprintf("automations/%s/automation.md", slug)
		if a.Worker != "" && b.Workers[a.Worker] == nil {
			addErr(p, fmt.Sprintf("unknown worker %q", a.Worker))
		}
		if a.Runner != "" && b.Runners[a.Runner] == nil {
			addErr(p, fmt.Sprintf("unknown runner %q", a.Runner))
		}
		if a.Stage != "" {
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
