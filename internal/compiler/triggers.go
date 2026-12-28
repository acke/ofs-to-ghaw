package compiler

import (
	"fmt"
	"maps"
	"slices"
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
	Err         error // a trigger that cannot be translated
}

const sameRepoPR = "github.event.pull_request.head.repo.full_name == github.repository"

// prActions and issueActions map OFS GitHub events to Actions activity types.
var prActions = map[string]string{
	"pull_request_opened":           "opened",
	"pull_request_ready_for_review": "ready_for_review",
	"pull_request_synchronize":      "synchronize",
	"pull_request_updated":          "synchronize",
	"pull_request_labeled":          "labeled",
	"pull_request_closed":           "closed",
	"pull_request_merged":           "closed",
}

var issueActions = map[string]string{
	"issue_created": "opened",
	"issue_opened":  "opened",
	"issue_labeled": "labeled",
}

// cronShorthand expands the OFS shorthands, which GitHub Actions does not accept.
var cronShorthand = map[string]string{
	"@annually": "0 0 1 1 *",
	"@yearly":   "0 0 1 1 *",
	"@monthly":  "0 0 1 * *",
	"@weekly":   "0 0 * * 0",
	"@daily":    "0 0 * * *",
	"@midnight": "0 0 * * *",
	"@hourly":   "0 * * * *",
}

// CompileTriggers translates OFS automation triggers into gh-aw `on:` + root `if:`.
// The caller overwrites the blocks of the replaced events, so their triggers need not be combined.
func CompileTriggers(a *ofs.Automation, forkGuard bool, replaced ...string) TriggerResult {
	res := TriggerResult{On: make(map[string]any)}
	warn := func(format string, args ...any) {
		res.Diagnostics = append(res.Diagnostics, Diagnostic{Level: "warning", Source: a.Slug, Message: fmt.Sprintf(format, args...)})
	}

	if len(a.Triggers) == 0 {
		res.On["workflow_dispatch"] = map[string]any{}
		return res
	}

	var prTypes, issueTypes, dispatchTypes []string
	alts := map[string][]alternative{}
	var schedules []map[string]any
	// guards holds one entry per trigger: the event it fires on and its filter conditions.
	var guards []triggerGuard

	for i, t := range a.Triggers {
		when := map[string][]string{}
		var g triggerGuard
		used := map[string]bool{}
		var event string // set for an event whose filters are merged across triggers
		filters := map[string][]string{}
		take := func(keys ...string) {
			for _, key := range keys {
				if v, ok := stringSliceFilter(t.Filter, key); ok {
					used[key] = true
					filters[key] = v
				}
			}
		}

		switch t.Provider {
		case "github":
			prAction, isPR := prActions[t.Event]
			issueAction, isIssue := issueActions[t.Event]

			if repos, ok := stringSliceFilter(t.Filter, "repos"); ok {
				repos = normalise(repos)
				used["repos"] = true
				when["repos"] = repos
				g.conds = append(g.conds, anyOf("github.repository == '%s'", repos))
			}
			labels, labelKey := labelFilter(t.Filter)
			labels = normalise(labels)

			switch {
			case isPR:
				res.IsPRTrigger = true
				when["type"] = []string{prAction}
				g.event = "github.event_name == 'pull_request' && github.event.action == '" + prAction + "'"
				if forkGuard {
					g.conds = append(g.conds, sameRepoPR)
				}
				if t.Event == "pull_request_merged" {
					g.conds = append(g.conds, "github.event.pull_request.merged == true")
					when["merged"] = []string{"true"}
				}
				take("paths")
				_, hasPaths := filters["paths"]
				used[labelKey] = true
				// A lone label trigger is gh-aw's idiomatic label_command.
				if len(a.Triggers) == 1 && prAction == "labeled" && len(labels) > 0 && !hasPaths {
					var name any = labels
					if len(labels) == 1 {
						name = labels[0]
					}
					res.On["label_command"] = map[string]any{"name": name, "events": []string{"pull_request"}}
					break
				}
				prTypes = appendUnique(prTypes, prAction)
				event = "pull_request"
				if len(labels) > 0 {
					when["labels"] = labels
				}
				g.addLabels(labels, prAction, "github.event.pull_request")
			case isIssue:
				used[labelKey] = true
				issueTypes = appendUnique(issueTypes, issueAction)
				g.event = "github.event_name == 'issues' && github.event.action == '" + issueAction + "'"
				g.addLabels(labels, issueAction, "github.event.issue")
			case t.Event == "issue_comment_created":
				used[labelKey] = true
				res.On["issue_comment"] = map[string]any{"types": []string{"created"}}
				g.event = "github.event_name == 'issue_comment'"
				g.addLabels(labels, "created", "github.event.issue")
			case t.Event == "push":
				event = "push"
				take("branches", "paths")
				g.event = "github.event_name == 'push'"
			case t.Event == "release_published":
				res.On["release"] = map[string]any{"types": []string{"published"}}
				g.event = "github.event_name == 'release'"
			case t.Event == "workflow_run_completed":
				event = "workflow_run"
				filters["branches"] = []string{"main"}
				take("workflows", "branches")
				g.event = "github.event_name == 'workflow_run'"
				if _, ok := stringSliceFilter(t.Filter, "branches"); !ok && !slices.Contains(replaced, event) {
					warn("trigger %s/%s: no filter.branches, so it only runs for runs on main; name other branches in filter.branches, such as [main, \"release/**\"] (gh-aw rejects a wildcard-only list)", t.Provider, t.Event)
				}
			default:
				eventType := "github-" + sanitizeEvent(t.Event)
				dispatchTypes = appendUnique(dispatchTypes, eventType)
				g.event = dispatchEvent(eventType)
				warn("unmapped GitHub event %q compiled to repository_dispatch", t.Event)
			}
		case "schedule":
			g.event = "github.event_name == 'schedule'"
			if t.Schedule != nil && strings.TrimSpace(t.Schedule.Cron) != "" {
				cron := strings.TrimSpace(t.Schedule.Cron)
				if strings.HasPrefix(cron, "@") {
					five, ok := cronShorthand[cron]
					if !ok {
						res.Err = fmt.Errorf("schedule %q is not supported; use a five-field cron expression", cron)
						return res
					}
					cron = five
				}
				entry := map[string]any{"cron": cron}
				if t.Schedule.Timezone != "" {
					entry["timezone"] = t.Schedule.Timezone
				}
				schedules = append(schedules, entry)
			}
		default:
			// webhook, linear, jira, slack, gitlab, etc. -> repository_dispatch + workflow_dispatch
			eventType := fmt.Sprintf("%s-%s", sanitizeEvent(t.Provider), sanitizeEvent(t.Event))
			if wh, ok := stringFilter(t.Filter, "webhook"); ok && wh != "" {
				used["webhook"] = true
				eventType = "webhook-" + sanitizeEvent(wh)
			}
			dispatchTypes = appendUnique(dispatchTypes, eventType)
			g.event = dispatchEvent(eventType)
			res.Diagnostics = append(res.Diagnostics, Diagnostic{
				Level:   "info",
				Source:  a.Slug,
				Message: fmt.Sprintf("external trigger %s/%s compiled to repository_dispatch (type %q) + workflow_dispatch; relay external webhooks to GitHub repository_dispatch", t.Provider, t.Event, eventType),
			})
		}

		for _, key := range slices.Sorted(maps.Keys(t.Filter)) {
			if !used[key] {
				warn("trigger %s/%s: filter %q is not supported and is ignored, so the workflow fires more often than declared", t.Provider, t.Event, key)
			}
		}
		guards = append(guards, g)
		if event != "" {
			alts[event] = append(alts[event], alternative{trigger: fmt.Sprintf("%d (%s)", i+1, t.Event), when: when, filters: filters})
		}
	}

	for _, event := range slices.Sorted(maps.Keys(alts)) {
		if slices.Contains(replaced, event) {
			res.On[event] = map[string]any{}
			continue
		}
		merged, err := mergeFilters(event, alts[event])
		if err != nil {
			res.Err = err
			return res
		}
		cfg := map[string]any{}
		for key, values := range merged {
			cfg[key] = values
		}
		switch event {
		case "pull_request":
			cfg["types"] = prTypes
		case "workflow_run":
			cfg["types"] = []string{"completed"}
		case "push":
			// gh-aw rejects a push with no ref filter. These match every ref, as an absent filter does.
			if _, ok := cfg["branches"]; !ok {
				cfg["branches"] = []string{"**"}
				cfg["tags"] = []string{"**"}
			}
		}
		res.On[event] = cfg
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
		if len(guards) > 1 {
			guards = append(guards, triggerGuard{event: "github.event_name == 'workflow_dispatch'"})
		}
	}
	if len(res.On) == 0 {
		res.On["workflow_dispatch"] = map[string]any{}
	}

	res.IfExpr = joinGuards(guards)
	return res
}

// triggerGuard is the `if:` contribution of one trigger.
type triggerGuard struct {
	event string
	conds []string
}

// addLabels requires one of labels: the label just added for "labeled" events,
// otherwise any label already on the subject.
func (g *triggerGuard) addLabels(labels []string, action, subject string) {
	if len(labels) == 0 {
		return
	}
	format := "contains(" + subject + ".labels.*.name, '%s')"
	if action == "labeled" {
		format = "github.event.label.name == '%s'"
	}
	g.conds = append(g.conds, anyOf(format, labels))
}

// joinGuards ORs triggers together, so one trigger's filter never blocks another.
func joinGuards(guards []triggerGuard) string {
	var clauses []string
	filtered := false
	for _, g := range guards {
		filtered = filtered || len(g.conds) > 0
		if len(guards) == 1 {
			clauses = g.conds
			break
		}
		clauses = append(clauses, "("+strings.Join(append([]string{g.event}, g.conds...), " && ")+")")
	}
	if !filtered {
		return ""
	}
	op := " || "
	if len(guards) == 1 {
		op = " && "
	}
	return fmt.Sprintf("${{ %s }}", strings.Join(clauses, op))
}

func dispatchEvent(eventType string) string {
	return "github.event_name == 'repository_dispatch' && github.event.action == '" + escapeSingleQuotes(eventType) + "'"
}

// anyOf renders format once per value, ORed together.
func anyOf(format string, values []string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, fmt.Sprintf(format, escapeSingleQuotes(v)))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " || ") + ")"
}

// labelFilter reads `label: x`, `labels: [x]`, or `labels: {in: [x]}` and
// returns the labels with the filter key they came from.
func labelFilter(filter map[string]any) ([]string, string) {
	for _, key := range []string{"label", "labels"} {
		if v, ok := stringSliceFilter(filter, key); ok {
			return v, key
		}
	}
	if m, ok := filter["labels"].(map[string]any); ok && len(m) == 1 {
		if v, ok := stringSliceFilter(m, "in"); ok {
			return v, "labels"
		}
	}
	return nil, ""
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
		if t == "" {
			return nil, false
		}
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

// normalise returns values as a set, so that equal filters compare and render alike.
func normalise(values []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(values)))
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
