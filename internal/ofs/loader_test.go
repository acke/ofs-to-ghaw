package ofs_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

func TestLoadAndValidateAcmeFactory(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "acme-factory")
	bundle, err := ofs.Load(dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	issues := ofs.Validate(bundle)
	if ofs.HasErrors(issues) {
		for _, iss := range issues {
			t.Errorf("unexpected validation issue: %s", iss)
		}
	}

	if bundle.Factory.Name != "acme-engineering" {
		t.Fatalf("got factory name %q, want acme-engineering", bundle.Factory.Name)
	}
	if bundle.Foreman() == nil || bundle.Foreman().Slug != "foreman" {
		t.Fatalf("expected foreman worker, got %v", bundle.Foreman())
	}

	// Verify OFS §4 skill precedence: worker skill overrides factory skill of the same name.
	autofix := bundle.Automations["pr-autofix"]
	if autofix == nil {
		t.Fatal("missing pr-autofix automation")
	}
	eff := bundle.ResolveAutomation(autofix)
	var foundOverride bool
	for _, sk := range eff.Skills {
		if sk.Name == "safe-patching" {
			if strings.Contains(sk.Body, "Respect PR author replies") {
				foundOverride = true
			} else {
				t.Errorf("expected worker-scoped safe-patching override, got factory default: %q", sk.Body)
			}
		}
	}
	if !foundOverride {
		t.Fatal("did not find safe-patching skill in resolved automation")
	}
}

func TestValidateRejectsMultipleForemen(t *testing.T) {
	b := &ofs.FactoryBundle{
		Factory: ofs.Factory{
			SchemaVersion: "0.2.0",
			Name:          "broken",
			Repositories:  []ofs.Repository{{Owner: "a", Name: "b"}},
		},
		Workers: map[string]*ofs.Worker{
			"f1": {Slug: "f1", WorkerRole: "foreman"},
			"f2": {Slug: "f2", WorkerRole: "foreman"},
		},
	}
	issues := ofs.Validate(b)
	if !ofs.HasErrors(issues) {
		t.Fatal("expected error for 2 foremen, got none")
	}
}

func TestExtendsTeamOverlay(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Base factory
	mustWrite("base/factory.yaml", `schemaVersion: "0.2.0"
name: base-raik
repositories:
  - owner: example
    name: template
workerDefaults:
  harness:
    type: claude-code
x-gh-aw:
  max-ai-credits: 250
`)
	mustWrite("base/workers/foreman/worker.md", `---
workerRole: foreman
---
Coordinate.
`)
	mustWrite("base/workers/reviewer/worker.md", `---
workerRole: review
description: Shared reviewer
---
## Steps
1. Check diff.
`)
	mustWrite("base/automations/ai-review/automation.md", `---
displayName: AI review
worker: reviewer
triggers:
  - provider: github
    event: pull_request_labeled
    filter:
      label: raik
---
Review the PR.
`)
	mustWrite("base/automations/ai-review-pi/automation.md", `---
displayName: AI review Pi
worker: reviewer
harness:
  type: pi
  model: fireworks/accounts/fireworks/models/glm-5p3
triggers:
  - provider: github
    event: pull_request_labeled
    filter:
      label: raik-pi
---
Review the PR.
`)

	// Team overlay extending ../base
	mustWrite("team-a/factory.yaml", `extends: ../base
name: team-a-raik
repositories:
  - owner: acme
    name: service-a
`)
	mustWrite("team-a/workers/reviewer/worker.md", `## Scope
Review only services/a/.
`)
	mustWrite("team-a/workers/reviewer/skills/team-rules/SKILL.md", `---
name: team-rules
---
Always check error wrapping.
`)
	mustWrite("team-a/automations/ai-review-pi/automation.md", `---
enabled: false
---
`)

	bundle, err := ofs.Load(filepath.Join(root, "team-a"))
	if err != nil {
		t.Fatalf("Load team-a: %v", err)
	}
	if issues := ofs.Validate(bundle); ofs.HasErrors(issues) {
		for _, iss := range issues {
			t.Errorf("validation issue: %s", iss)
		}
	}

	if bundle.Factory.Name != "team-a-raik" {
		t.Errorf("got name %q, want team-a-raik", bundle.Factory.Name)
	}
	if len(bundle.Factory.Repositories) != 1 || bundle.Factory.Repositories[0].Name != "service-a" {
		t.Errorf("repositories not overridden: %+v", bundle.Factory.Repositories)
	}
	if bundle.Foreman() == nil {
		t.Fatal("expected inherited foreman worker")
	}

	rev := bundle.Workers["reviewer"]
	if rev == nil {
		t.Fatal("missing reviewer worker")
	}
	if rev.WorkerRole != "review" {
		t.Errorf("got workerRole %q, want review", rev.WorkerRole)
	}
	if !strings.Contains(rev.Body, "## Scope") || !strings.Contains(rev.Body, "## Steps") {
		t.Errorf("expected merged Scope + Steps in reviewer body, got:\n%s", rev.Body)
	}
	if rev.Skills["team-rules"] == nil {
		t.Error("expected team-rules skill on reviewer")
	}

	if bundle.Automations["ai-review"] == nil {
		t.Fatal("expected inherited ai-review automation")
	}
	pi := bundle.Automations["ai-review-pi"]
	if pi == nil || pi.Enabled == nil || *pi.Enabled {
		t.Fatalf("expected ai-review-pi to be disabled by overlay, got %+v", pi)
	}
	if pi.Worker != "reviewer" || pi.Body != "Review the PR." {
		t.Errorf("expected ai-review-pi to inherit worker and body, got worker=%q body=%q", pi.Worker, pi.Body)
	}

	// Cycle detection
	mustWrite("cycle-a/factory.yaml", "extends: ../cycle-b\nname: a\n")
	mustWrite("cycle-b/factory.yaml", "extends: ../cycle-a\nname: b\n")
	if _, err := ofs.Load(filepath.Join(root, "cycle-a")); err == nil || !strings.Contains(err.Error(), "cyclic extends") {
		t.Errorf("expected cyclic extends error, got %v", err)
	}
}

func TestLoadSpecShapedRunnerAndRequiredRepos(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"factory.yaml":        "schemaVersion: \"0.2.0\"\nname: f\nrepositories: [{owner: a, name: b}]\n",
		"workers/f/worker.md": "---\nworkerRole: foreman\nrunner: l\nrequiredRepos: [{owner: o, name: r, codeForge: github}]\n---\nhi\n",
		"runners/l.yaml":      "instanceShape: {vcpus: 4, memoryGb: 8}\ncapabilities: {computerUse: true}\nplatform: {os: macos, arch: aarch64, mac: {version: \"15\"}}\n",
	} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := ofs.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	eff := b.ResolveAutomation(&ofs.Automation{})
	if eff.Runner.Platform.OS != "macos" || eff.Runner.Platform.Arch != "aarch64" {
		t.Errorf("platform: got %+v", eff.Runner.Platform)
	}
	if want := (ofs.Repository{Owner: "o", Name: "r", CodeForge: "github"}); len(eff.RequiredRepos) != 1 || eff.RequiredRepos[0] != want {
		t.Errorf("requiredRepos: got %+v", eff.RequiredRepos)
	}
}

func TestAutomationExtensionDoesNotLeak(t *testing.T) {
	b := &ofs.FactoryBundle{Factory: ofs.Factory{XGhAw: map[string]any{
		"permissions":  map[string]any{"contents": "read"},
		"safe-outputs": map[string]any{"noop": map[string]any{}},
	}}}
	b.ResolveAutomation(&ofs.Automation{XGhAw: map[string]any{
		"permissions":  map[string]any{"id-token": "write"},
		"safe-outputs": map[string]any{"merge-pull-request": map[string]any{}},
	}})
	other := b.ResolveAutomation(&ofs.Automation{}).XGhAw
	if len(other["permissions"].(map[string]any)) != 1 || len(other["safe-outputs"].(map[string]any)) != 1 {
		t.Errorf("one automation's x-gh-aw leaked into another: %+v", other)
	}
}

func TestMergeGhAw(t *testing.T) {
	got := ofs.MergeGhAw(
		map[string]any{"env": map[string]any{"A": 1}, "steps": []any{"a"}, "concurrency": map[string]any{"group": "x"}, "strict": false},
		map[string]any{"env": map[string]any{"B": 2}, "steps": []any{"b"}, "concurrency": map[string]any{"job-discriminator": "y"}, "strict": true},
	)
	want := map[string]any{"env": map[string]any{"A": 1, "B": 2}, "steps": []any{"a", "b"}, "concurrency": map[string]any{"job-discriminator": "y"}, "strict": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDeclaredAccessReplacesInherited(t *testing.T) {
	servers := func(names ...string) string {
		var b strings.Builder
		b.WriteString("mcpServers: {")
		for _, n := range names {
			b.WriteString(n + ": {url: https://" + n + ".example.com}, ")
		}
		return b.String() + "}\n"
	}
	root := t.TempDir()
	for rel, content := range map[string]string{
		"base/factory.yaml": "schemaVersion: \"0.2.0\"\nname: f\nrepositories: [{owner: a, name: b}]\nsecrets: [FACTORY]\n" + servers("factory") +
			"workerDefaults:\n  secrets: [DEFAULT]\n  " + servers("default"),
		"base/workers/inherit/worker.md":   "---\nworkerRole: foreman\n---\n",
		"base/workers/narrow/worker.md":    "---\nsecrets: [NARROW]\n" + servers("narrow") + "---\n",
		"base/workers/none/worker.md":      "---\nsecrets: []\n" + servers() + "---\n",
		"base/workers/nulls/worker.md":     "---\nsecrets: null\nmcpServers: null\n---\n",
		"overlay/factory.yaml":             "extends: ../base\n",
		"overlay/workers/narrow/worker.md": "---\nsecrets: [OVERLAY]\n" + servers("overlay") + "---\n",
	} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ factory, worker, secret, server string }{
		{"base", "inherit", "DEFAULT", "default"},
		{"base", "narrow", "NARROW", "narrow"},
		{"base", "none", "", ""},
		{"base", "nulls", "DEFAULT", "default"},
		{"overlay", "narrow", "OVERLAY", "overlay"},
		{"overlay", "none", "", ""},
	} {
		b, err := ofs.Load(filepath.Join(root, tt.factory))
		if err != nil {
			t.Fatal(err)
		}
		eff := b.ResolveAutomation(&ofs.Automation{Worker: tt.worker})
		var names []string
		for name := range eff.MCPServers {
			names = append(names, name)
		}
		if got := strings.Join(eff.Secrets, ","); got != tt.secret {
			t.Errorf("%s/%s secrets: got %q, want %q", tt.factory, tt.worker, got, tt.secret)
		}
		if got := strings.Join(names, ","); got != tt.server {
			t.Errorf("%s/%s mcpServers: got %q, want %q", tt.factory, tt.worker, got, tt.server)
		}
	}
}

func TestModelAndHarnessReplaceEachOther(t *testing.T) {
	codex := &ofs.HarnessConfig{Type: "codex", Model: "gpt-base", Auth: map[string]any{"source": "environment"}}
	for _, tt := range []struct {
		name             string
		defaults         ofs.WorkerDefaults
		worker           ofs.Worker
		auto             ofs.Automation
		wantModel        string // model shorthand
		wantType, wantHM string // harness type and model
	}{
		{"worker model replaces default harness", ofs.WorkerDefaults{Harness: codex}, ofs.Worker{Model: "claude-w"}, ofs.Automation{}, "claude-w", "", ""},
		{"automation model replaces worker harness", ofs.WorkerDefaults{}, ofs.Worker{Harness: codex}, ofs.Automation{Model: "claude-a"}, "claude-a", "", ""},
		{"harness replaces model", ofs.WorkerDefaults{Model: "claude-d"}, ofs.Worker{Harness: codex}, ofs.Automation{}, "", "codex", "gpt-base"},
		{"harness merges with harness", ofs.WorkerDefaults{Harness: codex}, ofs.Worker{Harness: &ofs.HarnessConfig{Model: "gpt-w"}}, ofs.Automation{}, "", "codex", "gpt-w"},
		{"nothing declared inherits", ofs.WorkerDefaults{Harness: codex}, ofs.Worker{}, ofs.Automation{}, "", "codex", "gpt-base"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.worker.WorkerRole = "foreman"
			b := &ofs.FactoryBundle{
				Factory: ofs.Factory{WorkerDefaults: &tt.defaults},
				Workers: map[string]*ofs.Worker{"f": &tt.worker},
			}
			eff := b.ResolveAutomation(&tt.auto)
			var h ofs.HarnessConfig
			if eff.Harness != nil {
				h = *eff.Harness
			}
			if eff.Model != tt.wantModel || h.Type != tt.wantType || h.Model != tt.wantHM {
				t.Errorf("got model %q, harness %q/%q", eff.Model, h.Type, h.Model)
			}
		})
	}
}
