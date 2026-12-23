package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

const blueprintFactory = `schemaVersion: "0.2.0"
name: f
repositories: [{owner: a, name: b}]
x-gh-aw: {enabled: true}
blueprint:
  worker: foreman
  start: {to: plan}
  stages:
    plan:
      worker: planner
      prompt: {file: stages/plan.md}
      gates:
        signoff: {prompt: "Is the plan safe?", outputs: approved or revise}
      to:
        - {stage: build, when: The plan is approved.}
        - {stage: end, when: Nothing to do.}
    build:
      stages:
        code: {worker: builder, prompt: Write the code., to: end}
      start: {to: code}
      to: end
`

// loadFactory loads files as a factory and requires it to be valid.
func loadFactory(t *testing.T, files map[string]string) *ofs.FactoryBundle {
	t.Helper()
	b := loadUnchecked(t, files)
	if issues := ofs.Validate(b); ofs.HasErrors(issues) {
		t.Fatalf("invalid factory: %v", issues)
	}
	return b
}

func loadUnchecked(t *testing.T, files map[string]string) *ofs.FactoryBundle {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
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
	return b
}

func blueprintFiles(factory string) map[string]string {
	const trigger = "triggers: [{provider: github, event: push, filter: {branches: [main]}}]\n"
	return map[string]string{
		"factory.yaml":                     factory,
		"stages/plan.md":                   "Write a plan.",
		"workers/foreman/worker.md":        "---\nworkerRole: foreman\n---\nCoordinate.\n",
		"workers/planner/worker.md":        "---\nworkerRole: triage\n---\nPlan carefully.\n",
		"workers/builder/worker.md":        "---\nworkerRole: implement\n---\nBuild it.\n",
		"automations/all/automation.md":    "---\n" + trigger + "---\ndo\n",
		"automations/one/automation.md":    "---\n" + trigger + "stage: plan\n---\ndo\n",
		"automations/worker/automation.md": "---\n" + trigger + "worker: builder\n---\ndo\n",
	}
}

func TestBlueprintPrompt(t *testing.T) {
	res, err := compiler.Compile(loadFactory(t, blueprintFiles(blueprintFactory)), compiler.Options{})
	if err != nil {
		t.Fatal(err)
	}
	content := map[string]string{}
	for _, f := range res.Files {
		content[f.RelPath] = f.Content
	}
	diags := map[string]string{}
	for _, d := range res.Diagnostics {
		diags[d.Source] += d.Message + "\n"
	}

	for _, want := range []string{"Write a plan.", "Expected answer: approved or revise", "Transition to `end`", "### Stage: code", "Write the code."} {
		if !strings.Contains(content["all.md"], want) {
			t.Errorf("all.md missing %q:\n%s", want, content["all.md"])
		}
	}
	for _, want := range []string{"plan/signoff", "code (builder), plan (planner)"} {
		if !strings.Contains(diags["all"], want) {
			t.Errorf("no warning mentions %q: %s", want, diags["all"])
		}
	}

	// A stage automation runs as the stage's worker and keeps the stage's gates.
	for _, want := range []string{"Plan carefully.", "Human gate `signoff`", "Write a plan."} {
		if !strings.Contains(content["one.md"], want) {
			t.Errorf("one.md missing %q:\n%s", want, content["one.md"])
		}
	}
	if !strings.Contains(diags["one"], "plan/signoff") || strings.Contains(diags["one"], "planner") {
		t.Errorf("one: want a gate warning and no worker warning, got %s", diags["one"])
	}

	// The blueprint belongs to its own worker.
	if strings.Contains(content["worker.md"], "Stage:") || diags["worker"] != "" {
		t.Errorf("worker.md should not include the blueprint, diagnostics %q:\n%s", diags["worker"], content["worker.md"])
	}
}

func TestInvalidBlueprint(t *testing.T) {
	for name, stage := range map[string]string{
		"unknown stage": "{prompt: x, to: nowhere}",
		"extends":       "{extends: warp/core@^1, to: end}",
		"worker":        "{worker: nobody, prompt: x, to: end}",
	} {
		root := t.TempDir()
		factory := "schemaVersion: \"0.2.0\"\nname: f\nrepositories: [{owner: a, name: b}]\nblueprint: {start: {to: s}, stages: {s: " + stage + "}}\n"
		if err := os.WriteFile(filepath.Join(root, "factory.yaml"), []byte(factory), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := ofs.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if !ofs.HasErrors(ofs.Validate(b)) {
			t.Errorf("%s: want a validation error", name)
		}
	}
}
