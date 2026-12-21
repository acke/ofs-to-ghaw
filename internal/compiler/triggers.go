package compiler

import (
	"fmt"
	"strings"

	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

// TriggerResult holds the compiled gh-aw `on:` map, optional root `if:` guard,
// and any diagnostics emitted during trigger translation.
type TriggerResult struct {
	On          map[string]any
	IfExpr      string
	IsPRTrigger bool
	Diagnostics []Diagnostic
}

// CompileTriggers translates OFS automation triggers into gh-aw `on:` + root `if:`.
func CompileTriggers(a *ofs.Automation, forkGuard bool) TriggerResult {
	res := TriggerResult{
		On: make(map[string]any),
	}
	var ifClauses []string

	if len(a.Triggers) == 0 {
		res.On["workflow_dispatch"] = map[string]any{}
		return res
	}

	// Single label-filtered PR trigger -> idiomatic gh-aw `label_command`.
	if len(a.Triggers) == 1 {
		t := a.Triggers[0]
		if t.Provider == "github" && t.Event == "pull_request_labeled" {
			if lbl, ok := stringFilter(t.Filter, "label"); ok && lbl != "" {
				res.On["label_command"] = map[string]any{
					"name":   lbl,
					"events": []string{"pull_request"},
				}
				res.IsPRTrigger = true
				if forkGuard {
					ifClauses = append(ifClauses, "github.event.pull_request.head.repo.full_name == github.repository")
				}
				res.IfExpr = joinIf(ifClauses)
				return res
			}
		}
	}

	var prTypes []string
	var issueTypes []string
	var schedules []map[string]any
	var dispatchTypes []string
	var prPaths []string

	for _, t := range a.Triggers {
		switch t.Provider {
		case "github":
			switch t.Event {
			case "pull_request_opened":
				prTypes = appendUnique(prTypes, "opened")
				res.IsPRTrigger = true
			case "pull_request_ready_for_review":
				prTypes = appendUnique(prTypes, "ready_for_review")
				res.IsPRTrigger = true
			case "pull_request_synchronize", "pull_request_updated":
				prTypes = appendUnique(prTypes, "synchronize")
				res.IsPRTrigger = true
			case "pull_request_labeled":
				prTypes = appendUnique(prTypes, "labeled")
				res.IsPRTrigger = true
				if lbl, ok := stringFilter(t.Filter, "label"); ok && lbl != "" {
					ifClauses = append(ifClauses, fmt.Sprintf("github.event.label.name == '%s'", escapeSingleQuotes(lbl)))
				}
			case "pull_request_closed":
				prTypes = appendUnique(prTypes, "closed")
				res.IsPRTrigger = true
			case "pull_request_merged":
				prTypes = appendUnique(prTypes, "closed")
				res.IsPRTrigger = true
				ifClauses = append(ifClauses, "github.event.pull_request.merged == true")
			case "issue_created", "issue_opened":
				issueTypes = appendUnique(issueTypes, "opened")
			case "issue_labeled":
				issueTypes = appendUnique(issueTypes, "labeled")
				if lbl, ok := stringFilter(t.Filter, "label"); ok && lbl != "" {
					ifClauses = append(ifClauses, fmt.Sprintf("github.event.label.name == '%s'", escapeSingleQuotes(lbl)))
				}
			case "issue_comment_created":
				res.On["issue_comment"] = map[string]any{"types": []string{"created"}}
			case "push":
				pushCfg := map[string]any{}
				if br, ok := stringSliceFilter(t.Filter, "branches"); ok && len(br) > 0 {
					pushCfg["branches"] = br
				}
				if p, ok := stringSliceFilter(t.Filter, "paths"); ok && len(p) > 0 {
					pushCfg["paths"] = p
				}
				res.On["push"] = pushCfg
			case "release_published":
				res.On["release"] = map[string]any{"types": []string{"published"}}
			case "workflow_run_completed":
				wr := map[string]any{
					"types":    []string{"completed"},
					"branches": []string{"main"},
				}
				if wf, ok := stringSliceFilter(t.Filter, "workflows"); ok && len(wf) > 0 {
					wr["workflows"] = wf
				}
				if br, ok := stringSliceFilter(t.Filter, "branches"); ok && len(br) > 0 {
					wr["branches"] = br
				}
				res.On["workflow_run"] = wr
			default:
				dispatchTypes = appendUnique(dispatchTypes, fmt.Sprintf("github-%s", sanitizeEvent(t.Event)))
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Level:   "warning",
					Source:  a.Slug,
					Message: fmt.Sprintf("unmapped GitHub event %q compiled to repository_dispatch", t.Event),
				})
			}
			if p, ok := stringSliceFilter(t.Filter, "paths"); ok && len(p) > 0 && res.IsPRTrigger {
				for _, pat := range p {
					prPaths = appendUnique(prPaths, pat)
				}
			}
		case "schedule":
			if t.Schedule != nil && strings.TrimSpace(t.Schedule.Cron) != "" {
				schedules = append(schedules, map[string]any{"cron": t.Schedule.Cron})
				if t.Schedule.Timezone != "" && strings.ToUpper(t.Schedule.Timezone) != "UTC" {
					res.Diagnostics = append(res.Diagnostics, Diagnostic{
						Level:   "warning",
						Source:  a.Slug,
						Message: fmt.Sprintf("GitHub Actions cron runs in UTC; OFS schedule.timezone %q must be adjusted manually", t.Schedule.Timezone),
					})
				}
			}
		default:
			// webhook, linear, jira, slack, gitlab, etc. -> repository_dispatch + workflow_dispatch
			eventType := fmt.Sprintf("%s-%s", sanitizeEvent(t.Provider), sanitizeEvent(t.Event))
			if wh, ok := stringFilter(t.Filter, "webhook"); ok && wh != "" {
				eventType = fmt.Sprintf("webhook-%s", sanitizeEvent(wh))
			}
			dispatchTypes = appendUnique(dispatchTypes, eventType)
			res.Diagnostics = append(res.Diagnostics, Diagnostic{
				Level:   "info",
				Source:  a.Slug,
				Message: fmt.Sprintf("external trigger %s/%s compiled to repository_dispatch (type %q) + workflow_dispatch; relay external webhooks to GitHub repository_dispatch", t.Provider, t.Event, eventType),
			})
		}
	}

	if len(prTypes) > 0 {
		pr := map[string]any{"types": prTypes}
		if len(prPaths) > 0 {
			pr["paths"] = prPaths
		}
		res.On["pull_request"] = pr
	}
	if len(issueTypes) > 0 {
		res.On["issues"] = map[string]any{"types": issueTypes}
	}
	if len(schedules) > 0 {
		res.On["schedule"] = schedules
	}
	if len(dispatchTypes) > 0 {
		res.On["repository_dispatch"] = map[string]any{"types": dispatchTypes}
		res.On["workflow_dispatch"] = map[string]any{}
	}
	if len(res.On) == 0 {
		res.On["workflow_dispatch"] = map[string]any{}
	}
	if res.IsPRTrigger && forkGuard {
		ifClauses = append([]string{"github.event.pull_request.head.repo.full_name == github.repository"}, ifClauses...)
	}

	res.IfExpr = joinIf(ifClauses)
	return res
}

func stringFilter(m map[string]any, key string) (string, bool) {
	if m == nil {
		return "", false
	}
	v, ok := m[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func stringSliceFilter(m map[string]any, key string) ([]string, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	switch t := v.(type) {
	case string:
		return []string{t}, true
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out, len(out) > 0
	case []string:
		return t, len(t) > 0
	default:
		return nil, false
	}
}

func appendUnique(list []string, val string) []string {
	for _, x := range list {
		if x == val {
			return list
		}
	}
	return append(list, val)
}

func escapeSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func sanitizeEvent(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	return s
}

func joinIf(clauses []string) string {
	if len(clauses) == 0 {
		return ""
	}
	return fmt.Sprintf("${{ %s }}", strings.Join(clauses, " && "))
}
