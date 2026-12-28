package compiler

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// alternative is what one trigger contributes to an event that has a single filter block.
type alternative struct {
	trigger string              // how the author can find it, for errors
	when    map[string][]string // what the `if:` guard is rendered from, in normal form
	filters map[string][]string // an absent key matches everything
}

// mergeFilters returns the filter block that, with the `if:` guard, matches what the triggers
// match between them. It is exact if, once covered triggers are dropped, the rest differ only
// in the guard or in one filter. Anything else is an error rather than a wider or narrower run.
func mergeFilters(event string, alts []alternative) (map[string][]string, error) {
	if event == "workflow_run" {
		unnamed := func(a alternative) bool { return a.filters["workflows"] == nil }
		if i := slices.IndexFunc(alts, unnamed); i >= 0 && slices.ContainsFunc(alts, func(a alternative) bool { return !unnamed(a) }) {
			return nil, fmt.Errorf("on.%s: trigger %s has no filter.workflows, so it means every workflow, which GitHub cannot express; name its workflows", event, alts[i].trigger)
		}
	}

	var kept []alternative
	for _, a := range alts {
		if !slices.ContainsFunc(kept, func(k alternative) bool { return k.covers(a) }) {
			kept = append(slices.DeleteFunc(kept, a.covers), a)
		}
	}

	first := kept[0]
	differs := func(field func(alternative) []string) bool {
		return slices.ContainsFunc(kept, func(a alternative) bool { return !sameList(field(a), field(first)) })
	}
	var differ []string
	for _, key := range []string{"type", "merged", "labels", "repos"} {
		if slices.ContainsFunc(kept, func(a alternative) bool { return !slices.Equal(a.when[key], first.when[key]) }) {
			differ = append(differ, key)
		}
	}
	guards := min(len(differ), 1) // the guard ORs the triggers, so all it holds counts as one difference

	merged := maps.Clone(first.filters)
	filters := 0
	for _, key := range []string{"branches", "paths", "workflows"} {
		if !differs(func(a alternative) []string { return a.filters[key] }) {
			continue
		}
		var union []string
		for _, a := range kept {
			for _, v := range a.filters[key] {
				union = appendUnique(union, v)
			}
		}
		if negated(union) {
			return nil, clash(event, kept, "have different "+key+" with negated patterns, which cannot be combined")
		}
		merged[key] = union
		differ = append(differ, key)
		filters++
	}
	if guards+filters > 1 {
		return nil, clash(event, kept, "differ in "+andList(differ)+", which one filter block cannot combine without changing when the workflow runs")
	}
	return merged, nil
}

func clash(event string, alts []alternative, problem string) error {
	names := make([]string, len(alts))
	for i, a := range alts {
		names[i] = a.trigger
	}
	return fmt.Errorf("on.%s: triggers %s %s; make them agree, set x-gh-aw.on.%s, or split them into separate automations (an event that matches several of them then starts several runs)",
		event, andList(names), problem, event)
}

func andList(items []string) string {
	last := len(items) - 1
	if last < 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:last], ", ") + " and " + items[last]
}

// covers reports whether a fires whenever b does.
func (a alternative) covers(b alternative) bool {
	for key, values := range a.when {
		if !slices.Equal(b.when[key], values) {
			return false
		}
	}
	for key, values := range a.filters {
		other, ok := b.filters[key]
		if !ok || !(sameList(other, values) || !negated(values) && !negated(other) && subset(other, values)) {
			return false
		}
	}
	return true
}

func subset(a, b []string) bool {
	return !slices.ContainsFunc(a, func(v string) bool { return !slices.Contains(b, v) })
}

// sameList ignores order, except where a negated pattern makes it matter.
func sameList(a, b []string) bool {
	return slices.Equal(a, b) || !negated(a) && !negated(b) && subset(a, b) && subset(b, a)
}

func negated(patterns []string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return strings.HasPrefix(p, "!") })
}
