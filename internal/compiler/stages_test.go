package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
	"gopkg.in/yaml.v3"
)

func splitFactory(stages string) map[string]string {
	files := blueprintFiles(`schemaVersion: "0.2.0"
name: f
repositories: [{owner: a, name: b}]
x-gh-aw: {enabled: true, split-stages: true, safe-outputs: {dispatch-workflow: [all-build]}}
blueprint:
  worker: foreman
  start: {to: plan}
  stages:
` + stages)
	delete(files, "automations/one/automation.md")
	delete(files, "automations/worker/automation.md")
	return files
}

const gatedStages = `
    plan:
      worker: planner
      prompt: Plan it.
      gates: {security: {prompt: "Secure?", outputs: yes or no}, signoff: {prompt: "Safe?", outputs: yes or no}}
      to: [{stage: build, when: Ready.}, {stage: plan, when: Unclear.}, {stage: end, when: Nothing to do.}]
    build: {worker: builder, prompt: Build it., to: review}
    review: {worker: planner, prompt: Review it., to: [{stage: build, when: Broken.}, {stage: end, when: Good.}]}
    unused: {prompt: x, to: end}
`

func compileFiles(t *testing.T, b *ofs.FactoryBundle) (map[string]string, string) {
	t.Helper()
	res, err := compiler.Compile(b, compiler.Options{DefaultEngine: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range res.Files {
		files[f.RelPath] = f.Content
	}
	var diags []string
	for _, d := range res.Diagnostics {
		diags = append(diags, d.Message)
	}
	return files, strings.Join(diags, "\n")
}

// dispatchTargets returns the workflows an agent may start.
func dispatchTargets(t *testing.T, content string) []string {
	t.Helper()
	var fm struct {
		SafeOutputs struct {
			Dispatch struct {
				Workflows []string `yaml:"workflows"`
			} `yaml:"dispatch-workflow"`
		} `yaml:"safe-outputs"`
	}
	if err := yaml.Unmarshal([]byte(strings.Split(content, "---\n")[1]), &fm); err != nil {
		t.Fatal(err)
	}
	return fm.SafeOutputs.Dispatch.Workflows
}

func TestSplitStages(t *testing.T) {
	files, diags := compileFiles(t, loadFactory(t, splitFactory(gatedStages)))

	// all-build is allowed in x-gh-aw, but must not let the plan stage skip its gate.
	for file, want := range map[string][]string{
		"all.md":        {"all-plan"},
		"all-plan.md":   {"all-plan-gate"},
		"all-build.md":  {"all-review"},
		"all-review.md": {"all-build"},
	} {
		if got := dispatchTargets(t, files[file]); !slices.Equal(got, want) {
			t.Errorf("%s may start %v, want %v", file, got, want)
		}
	}
	if len(files) != 5 {
		t.Errorf("want 4 agent workflows and 1 gate, got %d files", len(files))
	}
	for file, want := range map[string]string{"all-plan.md": "Plan carefully.", "all-build.md": "Build it.", "all.md": "Coordinate."} {
		if !strings.Contains(files[file], want) {
			t.Errorf("%s does not run as its own worker, missing %q", file, want)
		}
	}
	for _, want := range []string{"gate-plan-security, gate-plan-signoff", "loop through build"} {
		if !strings.Contains(diags, want) {
			t.Errorf("no diagnostic mentions %q:\n%s", want, diags)
		}
	}

	var gate struct {
		Jobs map[string]struct {
			Needs       string
			Environment string
		}
	}
	if err := yaml.Unmarshal([]byte(files["all-plan-gate.yml"]), &gate); err != nil {
		t.Fatal(err)
	}
	for job, want := range map[string][2]string{
		"gate-security": {"check", "gate-plan-security"},
		"gate-signoff":  {"gate-security", "gate-plan-signoff"},
		"continue":      {"gate-signoff", ""},
	} {
		if got := gate.Jobs[job]; got.Needs != want[0] || got.Environment != want[1] {
			t.Errorf("job %s: got %+v, want %v", job, got, want)
		}
	}

	ghAwCompile(t, files)
}

// ghAwCompile checks that gh aw accepts the files.
func ghAwCompile(t *testing.T, files map[string]string) {
	t.Helper()
	if exec.Command("gh", "aw", "version").Run() != nil {
		t.Log("gh aw extension not installed; not checking its compile")
		return
	}
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"git", "init", "-q"}, {"gh", "aw", "compile"}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}

func TestGatedStagesExample(t *testing.T) {
	b, err := ofs.Load(filepath.Join("..", "..", "examples", "gated-stages"))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := compileFiles(t, b)
	if len(files) != 5 {
		t.Errorf("want 5 files, got %d", len(files))
	}
	// Started by an issue, so the first stage must not be dispatched by the agent itself.
	if got := dispatchTargets(t, files["issue-to-pr.md"]); !slices.Equal(got, []string{"issue-to-pr-start"}) {
		t.Errorf("issue-to-pr.md may start %v", got)
	}
	start := files["issue-to-pr-start.yml"]
	for _, want := range []string{"issue-to-pr-${{ inputs.next }}.lock.yml", "- plan"} {
		if !strings.Contains(start, want) {
			t.Errorf("start workflow is missing %q:\n%s", want, start)
		}
	}
	if strings.Contains(start, "aw_context") {
		t.Error("the start workflow must not accept aw_context")
	}
	ghAwCompile(t, files)
}

func TestSplitStagesRejects(t *testing.T) {
	for want, stages := range map[string]string{
		"nested stages":  "    plan: {start: {to: x}, stages: {x: {prompt: x, to: end}}, to: end}\n",
		"restart itself": "    plan: {prompt: x, to: plan}\n",
		"has no `to`":    "    plan: {prompt: x}\n",
		"may only":       "    plan: {prompt: x, to: a b}\n    a b: {prompt: x, to: end}\n",
	} {
		_, err := compiler.Compile(loadFactory(t, splitFactory(stages)), compiler.Options{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error containing %q, got %v", want, err)
		}
	}
	files := splitFactory(gatedStages)
	files["automations/all-plan/automation.md"] = "---\nx-gh-aw: {split-stages: false}\n---\n"
	if _, err := compiler.Compile(loadFactory(t, files), compiler.Options{}); err == nil || !strings.Contains(err.Error(), "all-plan.md") {
		t.Errorf("want a file name clash error, got %v", err)
	}
}

// runScript runs a gate script with a fake gh that prints reply and logs its arguments.
func runScript(t *testing.T, script, reply string, ghFails bool, env ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$GH_LOG\"\nprintf '%s\\n' \"$GH_REPLY\"\n"
	if ghFails {
		fake += "exit 1\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "log")
	cmd := exec.Command("bash", script)
	cmd.Env = append([]string{
		"PATH=" + dir + ":" + os.Getenv("PATH"), "GH_LOG=" + out, "GH_REPLY=" + reply, "GITHUB_STEP_SUMMARY=" + out,
		"GITHUB_REPOSITORY=a/b", "GITHUB_RUN_ID=1", "GITHUB_REF_NAME=main",
	}, env...)
	err := cmd.Run()
	log, _ := os.ReadFile(out)
	return string(log), err
}

func TestGateFailsWithoutReviewers(t *testing.T) {
	env := []string{"ENVIRONMENTS=one two", "QUESTIONS=Safe?", "NEXT=build", "CONTEXT=# fake heading"}
	for _, tt := range []struct {
		name, reply string
		ghFails, ok bool
	}{
		{"reviewers", "1", false, true},
		{"no reviewers", "0", false, false},
		{"empty reply", "", false, false},
		{"environment missing", `{"message":"Not Found"}`, true, false},
		{"API error with a number", "1", true, false},
	} {
		log, err := runScript(t, "gate-check.sh", tt.reply, tt.ghFails, env...)
		if (err == nil) != tt.ok {
			t.Errorf("%s: passed = %v, want %v", tt.name, err == nil, tt.ok)
		}
		if !strings.Contains(log, "    # fake heading") {
			t.Errorf("%s: context not shown as plain text:\n%s", tt.name, log)
		}
	}
}

func TestGateContinuePassesAnswers(t *testing.T) {
	log, err := runScript(t, "gate-continue.sh", "- signoff: approved by kim. Keep it small", false,
		"WORKFLOW=all-build.lock.yml", "CONTEXT=$(touch pwned) @file")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"all-build.lock.yml", "context=$(touch pwned) @file", "approved by kim. Keep it small"} {
		if !strings.Contains(log, want) {
			t.Errorf("missing %q:\n%s", want, log)
		}
	}
	if log, err := runScript(t, "gate-continue.sh", "", true, "WORKFLOW=x", "CONTEXT=x"); err == nil || strings.Contains(log, "workflow\nrun") {
		t.Errorf("must not start the next stage when approvals cannot be read:\n%s", log)
	}
}
