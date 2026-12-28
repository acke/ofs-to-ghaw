package compiler

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// alternative is what one trigger contributes to an event that has a single filter block.
type alternative struct {
	guard   triggerGuard
	filters map[string][]string // an absent key matches everything
}

// mergeFilters returns the filter block that, with the `if:` guard, matches what the triggers
// match between them. It is exact if, once covered triggers are dropped, the rest differ only
// in the guard or in one filter. Anything else is an error rather than a wider or narrower run.
func mergeFilters(event string, alts []alternative) (map[string][]string, error) {
	var kept []alternative
	for _, a := range alts {
		if !slices.ContainsFunc(kept, func(k alternative) bool { return k.covers(a) }) {
			kept = append(slices.DeleteFunc(kept, a.covers), a)
		}
	}

	merged := map[string][]string{}
	for _, a := range kept {
		for key, values := range a.filters {
			for _, v := range values {
				merged[key] = appendUnique(merged[key], v)
			}
		}
	}

	var differ []string
	first := kept[0]
	if slices.ContainsFunc(kept, func(a alternative) bool {
		return a.guard.event != first.guard.event || !sameList(a.guard.conds, first.guard.conds)
	}) {
		differ = append(differ, "if")
	}
	for _, key := range slices.Sorted(maps.Keys(merged)) {
		if slices.ContainsFunc(kept, func(a alternative) bool { return !sameList(a.filters[key], first.filters[key]) }) {
			if negated(merged[key]) {
				return nil, fmt.Errorf("on.%s: triggers have different %s with negated patterns, which cannot be combined; split them into separate automations", event, key)
			}
			differ = append(differ, key)
		}
	}
	if len(differ) > 1 {
		return nil, fmt.Errorf("on.%s: triggers differ in %s, which one filter block cannot combine without changing when the workflow runs; split them into separate automations", event, strings.Join(differ, " and "))
	}
	return merged, nil
}

// covers reports whether a fires whenever b does.
func (a alternative) covers(b alternative) bool {
	if a.guard.event != b.guard.event || !subset(a.guard.conds, b.guard.conds) {
		return false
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
