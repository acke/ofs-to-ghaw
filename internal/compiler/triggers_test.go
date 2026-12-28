package compiler_test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
	"gopkg.in/yaml.v3"
)

func gh(event string, filter map[string]any) ofs.Trigger {
	return ofs.Trigger{Provider: "github", Event: event, Filter: filter}
}

func in(labels ...any) map[string]any { return map[string]any{"in": labels} }

func TestTriggerGuards(t *testing.T) {
	const labeledX = "github.event.label.name == 'x'"
	tests := []struct {
		name      string
		triggers  []ofs.Trigger
		forkGuard bool
		want      string
	}{
		{"spec labels.in", []ofs.Trigger{gh("issue_labeled", map[string]any{"labels": in("x")})}, false, "${{ " + labeledX + " }}"},
		{"label shorthand", []ofs.Trigger{gh("issue_labeled", map[string]any{"label": "x"})}, false, "${{ " + labeledX + " }}"},
		{"several labels", []ofs.Trigger{gh("issue_labeled", map[string]any{"labels": in("x", "it's")})}, false,
			"${{ (" + labeledX + " || github.event.label.name == 'it''s') }}"},
		{"repos and labels", []ofs.Trigger{gh("issue_labeled", map[string]any{"repos": []any{"a/b"}, "labels": in("x")})}, false,
			"${{ github.repository == 'a/b' && " + labeledX + " }}"},
		{"label already present", []ofs.Trigger{gh("pull_request_opened", map[string]any{"labels": in("x")})}, false,
			"${{ contains(github.event.pull_request.labels.*.name, 'x') }}"},
		{"no filters", []ofs.Trigger{gh("issue_opened", nil), gh("push", nil)}, false, ""},
		{"one trigger's filter does not block another", []ofs.Trigger{
			gh("pull_request_labeled", map[string]any{"labels": in("x")}),
			{Provider: "schedule", Event: "cron_fired", Schedule: &ofs.InlineSchedule{Cron: "0 6 * * *"}},
		}, true,
			"${{ (github.event_name == 'pull_request' && github.event.action == 'labeled' && github.event.pull_request.head.repo.full_name == github.repository && " +
				labeledX + ") || (github.event_name == 'schedule') }}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := compiler.CompileTriggers(&ofs.Automation{Slug: "a", Triggers: tt.triggers}, tt.forkGuard)
			if res.IfExpr != tt.want {
				t.Errorf("if:\n got %s\nwant %s", res.IfExpr, tt.want)
			}
			if len(res.Diagnostics) != 0 {
				t.Errorf("unexpected diagnostics: %v", res.Diagnostics)
			}
		})
	}
}

func TestLabelCommandAcceptsSpecLabels(t *testing.T) {
	res := compiler.CompileTriggers(&ofs.Automation{Triggers: []ofs.Trigger{
		gh("pull_request_labeled", map[string]any{"labels": in("x", "y")}),
	}}, true)
	want := map[string]any{"label_command": map[string]any{"name": []string{"x", "y"}, "events": []string{"pull_request"}}}
	if !reflect.DeepEqual(res.On, want) {
		t.Errorf("on: got %v, want %v", res.On, want)
	}
}

func TestUnsupportedFilterWarns(t *testing.T) {
	for _, filter := range []map[string]any{
		{"author": "x"},
		{"labels": map[string]any{"not_in": []any{"x"}}},
	} {
		res := compiler.CompileTriggers(&ofs.Automation{Triggers: []ofs.Trigger{gh("issue_labeled", filter)}}, false)
		if len(res.Diagnostics) != 1 || !strings.Contains(res.Diagnostics[0].Message, "not supported") {
			t.Errorf("filter %v: want one warning, got %v", filter, res.Diagnostics)
		}
	}
}

func TestScheduleTimezone(t *testing.T) {
	res := compiler.CompileTriggers(&ofs.Automation{Triggers: []ofs.Trigger{{
		Provider: "schedule", Event: "cron_fired",
		Schedule: &ofs.InlineSchedule{Cron: "0 6 * * *", Timezone: "Europe/Stockholm"},
	}}}, false)
	want := []map[string]any{{"cron": "0 6 * * *", "timezone": "Europe/Stockholm"}}
	if !reflect.DeepEqual(res.On["schedule"], want) {
		t.Errorf("schedule: got %v, want %v", res.On["schedule"], want)
	}
}

func TestDeniedHostsAndUnmappedSettings(t *testing.T) {
	b := &ofs.FactoryBundle{
		Factory: ofs.Factory{Name: "f", XGhAw: map[string]any{"enabled": true}, NetworkPolicy: &ofs.NetworkPolicy{DeniedHosts: []string{"bad.example.com"}}},
		Workers: map[string]*ofs.Worker{"f": {
			WorkerRole:    "foreman",
			Harness:       &ofs.HarnessConfig{Type: "claude-code", ReasoningLevel: "high"},
			Secrets:       []string{"MY_SECRET"},
			RequiredRepos: []ofs.Repository{{Owner: "o", Name: "r"}},
			Runner:        "l",
		}},
		Runners:     map[string]*ofs.Runner{"l": {Slug: "l", InstanceShape: map[string]any{"vcpus": 4}}},
		Automations: map[string]*ofs.Automation{"a": {Slug: "a", Triggers: []ofs.Trigger{gh("push", nil)}}},
	}
	res, err := compiler.Compile(b, compiler.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Files[0].Content, "blocked:\n    - bad.example.com") {
		t.Errorf("missing network.blocked:\n%s", res.Files[0].Content)
	}
	var diags strings.Builder
	for _, d := range res.Diagnostics {
		diags.WriteString(d.String() + "\n")
	}
	for _, want := range []string{"reasoningLevel", "MY_SECRET", "o/r", "instanceShape"} {
		if !strings.Contains(diags.String(), want) {
			t.Errorf("no diagnostic mentions %q:\n%s", want, diags.String())
		}
	}
}

func TestPushWithoutBranchFilterRunsOnEveryRef(t *testing.T) {
	everyRef := []string{"**"}
	cases := map[string]struct {
		filter map[string]any
		want   map[string]any
	}{
		"unfiltered": {nil, map[string]any{"branches": everyRef, "tags": everyRef}},
		"paths":      {map[string]any{"paths": []any{"src/**"}}, map[string]any{"branches": everyRef, "tags": everyRef, "paths": []string{"src/**"}}},
		"branches":   {map[string]any{"branches": []any{"main"}}, map[string]any{"branches": []string{"main"}}},
	}
	bundle := &ofs.FactoryBundle{
		Factory: ofs.Factory{
			SchemaVersion: "0.2.0",
			Name:          "f",
			Repositories:  []ofs.Repository{{Owner: "a", Name: "b"}},
			XGhAw:         map[string]any{"enabled": true},
		},
		Workers:     map[string]*ofs.Worker{"foreman": {Slug: "foreman", WorkerRole: "foreman"}},
		Automations: map[string]*ofs.Automation{},
	}
	for name, tt := range cases {
		triggers := []ofs.Trigger{gh("push", tt.filter)}
		if got := compiler.CompileTriggers(&ofs.Automation{Triggers: triggers}, true).On["push"]; !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: on.push = %v, want %v", name, got, tt.want)
		}
		bundle.Automations[name] = &ofs.Automation{Slug: name, Triggers: triggers}
	}

	res, err := compiler.Compile(bundle, compiler.Options{DefaultEngine: "claude"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	files := map[string]string{}
	for _, f := range res.Files {
		files[f.RelPath] = f.Content
	}
	ghAwCompile(t, files)
}

// testdata/trigger_cases.yaml is shared with ofs-to-ghaw-rs.
func TestTriggerCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/trigger_cases.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string
		Triggers []ofs.Trigger
		On       map[string]any
		If       string
		Error    string
		Warnings int
	}
	if err := yaml.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, tt := range cases {
		t.Run(tt.Name, func(t *testing.T) {
			res := compiler.CompileTriggers(&ofs.Automation{Slug: "a", Triggers: tt.Triggers}, true)
			if tt.Error != "" {
				if res.Err == nil || !strings.Contains(res.Err.Error(), tt.Error) {
					t.Fatalf("want error with %q, got %v and on: %v", tt.Error, res.Err, res.On)
				}
				return
			}
			if res.Err != nil {
				t.Fatal(res.Err)
			}
			out, err := yaml.Marshal(res.On)
			if err != nil {
				t.Fatal(err)
			}
			var on map[string]any
			if err := yaml.Unmarshal(out, &on); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(on, tt.On) {
				t.Errorf("on: got %v, want %v", on, tt.On)
			}
			if res.IfExpr != tt.If {
				t.Errorf("if:\n got %s\nwant %s", res.IfExpr, tt.If)
			}
			if len(res.Diagnostics) != tt.Warnings {
				t.Errorf("want %d warnings, got %v", tt.Warnings, res.Diagnostics)
			}
			// gh aw accepts each result.
			files[tt.Name+".md"] = "---\non:\n  " + strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "\n  ") + "\n---\nGo.\n"
		})
	}
	ghAwCompile(t, files)
}
