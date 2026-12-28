package compiler_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

// A model of which GitHub events a filter block lets through.
type ghEvent struct {
	name, action, branch, tag, path, workflow, label, repo string
	merged                                                 bool
}

func matches(patterns []string, value string) bool {
	hit := false
	for _, p := range patterns {
		glob, negate := strings.CutPrefix(p, "!")
		prefix, wild := strings.CutSuffix(glob, "**")
		if glob == value || wild && strings.HasPrefix(value, prefix) {
			hit = !negate
		}
	}
	return hit
}

func passes(filters map[string][]string, e ghEvent) bool {
	if e.name == "push" && e.tag != "" {
		// Path filters are not evaluated for tags; a branch filter alone excludes them.
		if tags, ok := filters["tags"]; ok {
			return matches(tags, e.tag)
		}
		return filters["branches"] == nil
	}
	if b := filters["branches"]; e.name != "pull_request" && (b != nil && !matches(b, e.branch) || b == nil && filters["tags"] != nil) {
		return false
	}
	if p := filters["paths"]; p != nil && !matches(p, e.path) {
		return false
	}
	w := filters["workflows"]
	return w == nil || slices.Contains(w, e.workflow)
}

// declared is what one OFS trigger asks for.
func declared(t ofs.Trigger, e ghEvent) bool {
	name, action := "push", ""
	switch {
	case strings.HasPrefix(t.Event, "pull_request"):
		name, action = "pull_request", strings.TrimPrefix(t.Event, "pull_request_")
	case strings.HasPrefix(t.Event, "workflow_run"):
		name, action = "workflow_run", "completed"
	}
	want := func(key string) []string { v, _ := t.Filter[key].([]string); return v }
	if action == "merged" {
		if !e.merged {
			return false
		}
		action = "closed"
	}
	if e.name != name || e.action != action {
		return false
	}
	if r := want("repos"); r != nil && !slices.Contains(r, e.repo) {
		return false
	}
	if l := want("labels"); l != nil && !slices.Contains(l, e.label) {
		return false
	}
	filters := map[string][]string{}
	for _, key := range []string{"branches", "paths", "workflows"} {
		if v := want(key); v != nil {
			filters[key] = v
		}
	}
	if name == "workflow_run" && filters["branches"] == nil {
		filters["branches"] = []string{"main"}
	}
	return passes(filters, e)
}

func compiled(t *testing.T, res compiler.TriggerResult, e ghEvent) bool {
	t.Helper()
	cfg, ok := res.On[e.name].(map[string]any)
	if !ok {
		return false
	}
	filters := map[string][]string{}
	for key, v := range cfg {
		filters[key] = v.([]string)
	}
	if types := filters["types"]; types != nil && !slices.Contains(types, e.action) {
		return false
	}
	if !passes(filters, e) {
		return false
	}
	if res.IfExpr == "" {
		return true
	}
	src := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(res.IfExpr, "${{ "), " }}"), "'", `"`)
	expr, err := parser.ParseExpr(src)
	if err != nil {
		t.Fatalf("%s: %v", res.IfExpr, err)
	}
	return eval(t, expr, e).(bool)
}

func eval(t *testing.T, x ast.Expr, e ghEvent) any {
	t.Helper()
	switch n := x.(type) {
	case *ast.ParenExpr:
		return eval(t, n.X, e)
	case *ast.BasicLit:
		s, err := strconv.Unquote(n.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s
	case *ast.Ident:
		return n.Name == "true"
	case *ast.CallExpr: // contains(<subject>.labels.*.name, x) does not parse as Go
		t.Fatal("unexpected call")
	case *ast.BinaryExpr:
		switch n.Op {
		case token.LAND:
			return eval(t, n.X, e).(bool) && eval(t, n.Y, e).(bool)
		case token.LOR:
			return eval(t, n.X, e).(bool) || eval(t, n.Y, e).(bool)
		case token.EQL:
			return eval(t, n.X, e) == eval(t, n.Y, e)
		}
	case *ast.SelectorExpr:
		var path []string
		for s := ast.Expr(n); ; {
			if sel, ok := s.(*ast.SelectorExpr); ok {
				path, s = append([]string{sel.Sel.Name}, path...), sel.X
				continue
			}
			path = append([]string{s.(*ast.Ident).Name}, path...)
			break
		}
		switch strings.Join(path, ".") {
		case "github.event_name":
			return e.name
		case "github.event.action":
			return e.action
		case "github.repository":
			return e.repo
		case "github.event.label.name":
			return e.label
		case "github.event.pull_request.merged":
			return e.merged
		}
	}
	t.Fatalf("unknown expression %T", x)
	return nil
}

// rewritten asks for the same as t with its lists reordered and repeated, and may then
// drop one filter, so that equal lists written differently meet often.
func rewritten(r *rand.Rand, t ofs.Trigger) ofs.Trigger {
	f := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(t.Filter)) {
		v := slices.Clone(t.Filter[key].([]string))
		if !slices.ContainsFunc(v, func(p string) bool { return strings.HasPrefix(p, "!") }) {
			slices.Reverse(v)
			if r.IntN(2) == 0 {
				v = append(v, v[0])
			}
		}
		f[key] = v
	}
	if r.IntN(2) == 0 {
		delete(f, []string{"paths", "branches"}[r.IntN(2)])
	}
	return gh(t.Event, f)
}

func TestMergedTriggersFireExactlyWhenDeclared(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	pick := func(from ...string) string { return from[r.IntN(len(from))] }
	list := func(f map[string]any, key string, from ...[]string) {
		if r.IntN(3) == 0 {
			f[key] = from[r.IntN(len(from))]
		}
	}
	var events []ghEvent
	for _, repo := range []string{"o/a", "o/b", "o/c"} {
		for _, path := range []string{"a/x", "a/y", "b/x"} {
			for _, branch := range []string{"main", "dev", "release/1"} {
				events = append(events, ghEvent{name: "push", branch: branch, path: path, repo: repo})
				for _, w := range []string{"ci", "lint"} {
					events = append(events, ghEvent{name: "workflow_run", action: "completed", branch: branch, workflow: w, repo: repo})
				}
			}
			events = append(events, ghEvent{name: "push", tag: "v1", path: path, repo: repo})
			for _, action := range []string{"opened", "closed", "labeled"} {
				for _, label := range []string{"bug", "docs"} {
					for _, merged := range []bool{false, true} {
						events = append(events, ghEvent{name: "pull_request", action: action, label: label, merged: merged, path: path, repo: repo})
					}
				}
			}
		}
	}

	// Several entries, reordered and repeated: the same set must be treated as the same filter.
	paths := [][]string{{"a/**"}, {"b/**"}, {"a/**", "b/**"}, {"b/**", "a/**", "b/**"}, {"a/**", "!a/y"}, {"a/**", "!a/y", "a/**"}}
	repos := [][]string{{"o/a"}, {"o/b"}, {"o/a", "o/b"}, {"o/b", "o/a"}, {"o/a", "o/a"}}
	labels := [][]string{{"bug"}, {"docs"}, {"bug", "docs"}, {"docs", "bug"}, {"bug", "bug"}}
	workflows := [][]string{{"ci"}, {"lint"}, {"ci", "lint"}, {"lint", "ci"}, {"ci", "ci"}}
	branches := [][]string{{"main"}, {"dev"}, {"main", "dev"}, {"dev", "main"}, {"main", "main"}}
	compiledSets := 0
	for set := range 1000 {
		kind := pick("push", "pull_request", "workflow_run")
		triggers := make([]ofs.Trigger, 1+r.IntN(3))
		for i := range triggers {
			f := map[string]any{}
			list(f, "repos", repos...)
			event := kind
			switch kind {
			case "push":
				list(f, "branches", append(branches, []string{"release/**", "!release/1"}, []string{"release/**", "!release/1", "release/**"})...)
				list(f, "paths", paths...)
			case "pull_request":
				event = pick("pull_request_opened", "pull_request_closed", "pull_request_merged")
				list(f, "paths", paths...)
				// Labels on "labeled" alone, so that no condition needs contains().
				if r.IntN(3) == 0 {
					event = "pull_request_labeled"
					f["labels"] = labels[r.IntN(len(labels))]
				}
			case "workflow_run":
				event = "workflow_run_completed"
				f["workflows"] = workflows[r.IntN(len(workflows))]
				list(f, "branches", branches...)
			}
			triggers[i] = gh(event, f)
			if i > 0 && r.IntN(2) == 0 {
				triggers[i] = rewritten(r, triggers[i-1])
			}
		}
		// A lone label trigger becomes label_command, which gh-aw matches itself.
		if len(triggers) == 1 && triggers[0].Event == "pull_request_labeled" {
			continue
		}
		res := compiler.CompileTriggers(&ofs.Automation{Slug: "a", Triggers: triggers}, false)
		if res.Err != nil {
			continue
		}
		compiledSets++
		for _, e := range events {
			want := slices.ContainsFunc(triggers, func(tr ofs.Trigger) bool { return declared(tr, e) })
			if got := compiled(t, res, e); got != want {
				t.Fatalf("set %d %+v: event %+v fires %v, declared %v\non: %v\nif: %s", set, triggers, e, got, want, res.On, res.IfExpr)
			}
		}
	}
	if compiledSets < 300 {
		t.Fatalf("only %d sets compiled", compiledSets)
	}
}
