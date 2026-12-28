package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

func TestCompileAcmeFactory(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "acme-factory")
	bundle, err := ofs.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	res, err := compiler.Compile(bundle, compiler.Options{
		DefaultEngine:  "claude",
		ForkGuard:      true,
		IncludeScorers: true,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	// 5 automations + 1 scorer = 6 workflows
	if len(res.Files) != 6 {
		t.Fatalf("expected 6 generated files, got %d", len(res.Files))
	}

	byName := make(map[string]string, len(res.Files))
	for _, f := range res.Files {
		byName[f.RelPath] = f.Content
	}

	// Check label_command + fork guard on pr-review
	review := byName["pr-review.md"]
	if !strings.Contains(review, "label_command:") || !strings.Contains(review, "name: ai-review") {
		t.Errorf("pr-review.md missing label_command:\n%s", review)
	}
	if !strings.Contains(review, "head.repo.full_name == github.repository") {
		t.Errorf("pr-review.md missing fork guard")
	}

	// Check push-to-pull-request-branch + worker skill override on pr-autofix
	autofix := byName["pr-autofix.md"]
	if !strings.Contains(autofix, "push-to-pull-request-branch:") {
		t.Errorf("pr-autofix.md missing push-to-pull-request-branch")
	}
	if !strings.Contains(autofix, "Respect PR author replies") {
		t.Errorf("pr-autofix.md missing worker-scoped skill override")
	}

	// Check cron schedule on nightly-triage
	nightly := byName["nightly-triage.md"]
	if !strings.Contains(nightly, "0 6 * * 1-5") {
		t.Errorf("nightly-triage.md missing cron schedule")
	}

	// Check external webhook -> repository_dispatch on webhook-alert
	webhook := byName["webhook-alert.md"]
	if !strings.Contains(webhook, "repository_dispatch:") || !strings.Contains(webhook, "webhook-pager") {
		t.Errorf("webhook-alert.md missing repository_dispatch:\n%s", webhook)
	}

	// Check scorer workflow
	scorer := byName["scorer-pr-quality.md"]
	if !strings.Contains(scorer, "workflow_run:") || !strings.Contains(scorer, "0.80") {
		t.Errorf("scorer-pr-quality.md missing workflow_run or threshold:\n%s", scorer)
	}
}

func TestEndToEndGhAwCompile(t *testing.T) {
	if _, err := exec.LookPath("gh"); err != nil {
		t.Skip("gh CLI not installed")
	}
	if err := exec.Command("gh", "aw", "version").Run(); err != nil {
		t.Skip("gh aw extension not installed")
	}

	dir := filepath.Join("..", "..", "examples", "acme-factory")
	bundle, err := ofs.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Keys the compiler has no knowledge of must reach gh aw and be accepted by it.
	bundle.Automations["pr-review"].XGhAw = map[string]any{
		"max-turns":  7,
		"runtimes":   map[string]any{"node": map[string]any{"version": "22"}},
		"post-steps": []any{map[string]any{"name": "Done", "run": "echo done"}},
		"on":         map[string]any{"reaction": "eyes"},
	}

	res, err := compiler.Compile(bundle, compiler.Options{
		DefaultEngine:  "claude",
		ForkGuard:      true,
		IncludeScorers: true,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	tmp := t.TempDir()
	// gh aw compile requires a git repository root.
	gitInit := exec.Command("git", "init", "-q", "-b", "main")
	gitInit.Dir = tmp
	if out, err := gitInit.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, string(out))
	}

	wfDir := filepath.Join(tmp, ".github", "workflows")
	if err := compiler.WriteFiles(wfDir, res.Files); err != nil {
		t.Fatalf("WriteFiles: %v", err)
	}

	var ids []string
	for _, f := range res.Files {
		ids = append(ids, strings.TrimSuffix(f.RelPath, ".md"))
	}
	cmd := exec.Command("gh", append([]string{"aw", "compile"}, ids...)...)
	cmd.Dir = tmp
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gh aw compile failed: %v\noutput:\n%s", err, string(out))
	}

	for _, id := range ids {
		lockPath := filepath.Join(wfDir, id+".lock.yml")
		if _, err := os.Stat(lockPath); err != nil {
			t.Errorf("expected compiled lock file %s: %v", lockPath, err)
		}
	}
}

func TestHarnessAuthPreStepsAndThreatDetectionOverride(t *testing.T) {
	bundle := &ofs.FactoryBundle{
		Factory: ofs.Factory{
			SchemaVersion: "0.2.0",
			Name:          "raik-test",
			Repositories:  []ofs.Repository{{Owner: "acme", Name: "app"}},
			XGhAw:         map[string]any{"enabled": true},
			WorkerDefaults: &ofs.WorkerDefaults{
				Harness: &ofs.HarnessConfig{
					Type: "claude-code",
					Auth: map[string]any{
						"type":     "github-oidc",
						"provider": "anthropic",
					},
				},
			},
		},
		Workers: map[string]*ofs.Worker{
			"foreman":  {Slug: "foreman", WorkerRole: "foreman"},
			"reviewer": {Slug: "reviewer", WorkerRole: "review"},
		},
		Automations: map[string]*ofs.Automation{
			"ai-review": {
				Slug:   "ai-review",
				Worker: "reviewer",
				Triggers: []ofs.Trigger{{
					Provider: "github",
					Event:    "pull_request_labeled",
					Filter:   map[string]any{"label": "raik"},
				}},
			},
			"ai-review-pi": {
				Slug:   "ai-review-pi",
				Worker: "reviewer",
				Harness: &ofs.HarnessConfig{
					Type:  "pi",
					Model: "fireworks/accounts/fireworks/models/glm-5p3",
				},
				Triggers: []ofs.Trigger{{
					Provider: "github",
					Event:    "pull_request_labeled",
					Filter:   map[string]any{"label": "raik-pi"},
				}},
				XGhAw: map[string]any{
					"pre-steps": []any{map[string]any{
						"name": "Fetch key",
						"id":   "fireworks_key",
						"run":  "echo key=test",
					}},
					"engine": map[string]any{
						"env": map[string]string{
							"OPENAI_BASE_URL": "https://api.fireworks.ai/inference/v1",
							"CODEX_API_KEY":   "${{ steps.fireworks_key.outputs.key }}",
							"OPENAI_API_KEY":  "${{ steps.fireworks_key.outputs.key }}",
						},
					},
					"safe-outputs": map[string]any{
						"threat-detection": map[string]any{
							"report-as-issue": false,
							"engine": map[string]any{
								"id":    "claude",
								"model": "detection",
								"auth": map[string]any{
									"type":     "github-oidc",
									"provider": "anthropic",
								},
							},
						},
					},
				},
			},
		},
	}

	res, err := compiler.Compile(bundle, compiler.Options{DefaultEngine: "claude"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	byName := make(map[string]string, len(res.Files))
	for _, f := range res.Files {
		byName[f.RelPath] = f.Content
	}

	// Claude review inherits harness.auth into engine.auth.
	rev := byName["ai-review.md"]
	if !strings.Contains(rev, "type: github-oidc") || !strings.Contains(rev, "provider: anthropic") {
		t.Errorf("ai-review.md missing engine.auth from harness.auth:\n%s", rev)
	}

	// Pi review gets pre-steps, keeps pi/fireworks fields + custom env, does not
	// inherit Claude's harness.auth on engine, and keeps review role safe-outputs
	// despite overriding threat-detection.
	pi := byName["ai-review-pi.md"]
	for _, want := range []string{
		"pre-steps:",
		"id: fireworks_key",
		"id: pi",
		"model-provider: openai",
		"api.fireworks.ai",
		"steps.fireworks_key.outputs.key",
		"create-pull-request-review-comment:",
		"submit-pull-request-review:",
		"model: detection",
	} {
		if !strings.Contains(pi, want) {
			t.Errorf("ai-review-pi.md missing %q:\n%s", want, pi)
		}
	}
}

func TestExtensionPassthrough(t *testing.T) {
	b := &ofs.FactoryBundle{
		Factory: ofs.Factory{Name: "f", XGhAw: map[string]any{
			"enabled":         true,
			"some-future-key": "kept",
			"steps":           []any{map[string]any{"run": "echo extra"}},
			"on":              map[string]any{"reaction": "eyes"},
			"network":         map[string]any{"allowed-input": true},
			"permissions":     map[string]any{"actions": "read"},
			"fork-guard":      false,
			"protected-files": []any{"go.mod"},
		}},
		Workers: map[string]*ofs.Worker{"f": {WorkerRole: "foreman", Runner: "l"}},
		Runners: map[string]*ofs.Runner{"l": {SetupCommands: []string{"echo setup"}}},
		Automations: map[string]*ofs.Automation{"a": {
			Slug: "a", Triggers: []ofs.Trigger{gh("push", nil)}, XGhAw: map[string]any{"name": "Custom"},
		}},
		Scorers: map[string]*ofs.Scorer{"s": {Slug: "s", Name: "s"}},
	}
	b.Factory.NetworkPolicy = &ofs.NetworkPolicy{AllowedHosts: []string{"ok.example.com"}}
	res, err := compiler.Compile(b, compiler.Options{IncludeScorers: true})
	if err != nil {
		t.Fatal(err)
	}
	wf, scorer := res.Files[0].Content, res.Files[1].Content
	for _, want := range []string{
		"some-future-key: kept", "echo setup", "echo extra", "reaction: eyes", "push:\n    branches:\n      - '**'",
		"allowed-input: true", "ok.example.com", "actions: read", "contents: read", "- `go.mod`",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("workflow missing %q:\n%s", want, wf)
		}
	}
	for _, reject := range []string{"enabled:", "fork-guard", "protected-files:"} {
		if strings.Contains(wf, reject) {
			t.Errorf("compiler setting %q leaked into frontmatter", reject)
		}
	}
	for _, want := range []string{"some-future-key: kept", "- Custom"} {
		if !strings.Contains(scorer, want) {
			t.Errorf("scorer missing %q:\n%s", want, scorer)
		}
	}
}

func TestInvalidCompilerSettingsFail(t *testing.T) {
	for key, val := range map[string]any{"enabled": "true", "fork-guard": "false", "protected-files": "go.mod"} {
		b := &ofs.FactoryBundle{
			Factory:     ofs.Factory{XGhAw: ofs.MergeGhAw(map[string]any{"enabled": true}, map[string]any{key: val})},
			Automations: map[string]*ofs.Automation{"a": {Slug: "a"}},
		}
		if _, err := compiler.Compile(b, compiler.Options{}); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: want error naming the key, got %v", key, err)
		}
	}
}

func TestScorerAppliesExecutionSettings(t *testing.T) {
	b := &ofs.FactoryBundle{
		Factory: ofs.Factory{
			Name:          "f",
			XGhAw:         map[string]any{"enabled": true},
			MCPServers:    map[string]ofs.MCPServerEntry{"factory": {URL: "https://factory.example.com"}},
			NetworkPolicy: &ofs.NetworkPolicy{AllowedHosts: []string{"ok.example.com"}, DeniedHosts: []string{"bad.example.com"}},
		},
		Runners: map[string]*ofs.Runner{"l": {
			Slug: "l", SetupCommands: []string{"echo setup"}, XGhAw: map[string]any{"runs-on": "ubuntu-24.04-arm"},
		}},
		Scorers: map[string]*ofs.Scorer{"s": {
			Slug: "s", Name: "s", Runner: "l",
			MCPServers: map[string]ofs.MCPServerEntry{"own": {URL: "https://own.example.com"}},
		}},
	}
	res, err := compiler.Compile(b, compiler.Options{IncludeScorers: true})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Files[0].Content
	for _, want := range []string{"url: https://own.example.com", "- own.example.com", "- ok.example.com", "- bad.example.com", "echo setup", "runs-on: ubuntu-24.04-arm"} {
		if !strings.Contains(got, want) {
			t.Errorf("scorer missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "factory.example.com") {
		t.Errorf("scorer kept an inherited MCP server it replaced:\n%s", got)
	}
}

func TestNonLinuxRunnerFails(t *testing.T) {
	compile := func(platform string, ext map[string]any) error {
		b := &ofs.FactoryBundle{
			Factory:     ofs.Factory{Name: "f", WorkerDefaults: &ofs.WorkerDefaults{Runner: "r"}, XGhAw: ofs.MergeGhAw(map[string]any{"enabled": true}, ext)},
			Runners:     map[string]*ofs.Runner{"r": {Slug: "r", Platform: ofs.Platform{OS: platform}}},
			Automations: map[string]*ofs.Automation{"a": {Slug: "a"}},
		}
		_, err := compiler.Compile(b, compiler.Options{})
		return err
	}
	for _, platform := range []string{"macos", "windows"} {
		if err := compile(platform, nil); err == nil || !strings.Contains(err.Error(), platform) {
			t.Errorf("%s: want error naming the platform, got %v", platform, err)
		}
	}
	if err := compile("linux", nil); err != nil {
		t.Errorf("linux: %v", err)
	}
	if err := compile("macos", map[string]any{"runs-on": "ubuntu-latest"}); err != nil {
		t.Errorf("runs-on override: %v", err)
	}
}

func TestOnlyEnabledAutomationsAreGenerated(t *testing.T) {
	on, off := map[string]any{"enabled": true}, map[string]any{"enabled": false}
	disabled := false
	for _, tt := range []struct {
		name    string
		factory map[string]any
		auto    ofs.Automation
		want    string // skip reason, "" when generated
	}{
		{"enabled on automation", nil, ofs.Automation{XGhAw: on}, ""},
		{"enabled on factory", on, ofs.Automation{}, ""},
		{"automation opts out", on, ofs.Automation{XGhAw: off}, "x-gh-aw.enabled is false"},
		{"other keys do not opt in", map[string]any{"max-turns": 3}, ofs.Automation{}, "Set x-gh-aw.enabled: true"},
		{"other target", nil, ofs.Automation{XTarget: "warp"}, "x-target: warp"},
		{"opted out with target", on, ofs.Automation{XGhAw: off, XTarget: "warp"}, "x-target: warp"},
		{"OFS enabled false", on, ofs.Automation{Enabled: &disabled}, "enabled is false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.auto.Slug = "a"
			res, err := compiler.Compile(&ofs.FactoryBundle{
				Factory:     ofs.Factory{Name: "f", XGhAw: tt.factory},
				Automations: map[string]*ofs.Automation{"a": &tt.auto},
				Scorers:     map[string]*ofs.Scorer{"s": {Slug: "s", Name: "s", XTarget: "warp", XGhAw: off}},
			}, compiler.Options{IncludeScorers: true})
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" {
				if len(res.Files) != 1 || len(res.Skipped) != 1 {
					t.Fatalf("want automation generated and scorer skipped, got %d files, skipped %v", len(res.Files), res.Skipped)
				}
				return
			}
			if len(res.Files) != 0 || len(res.Skipped) != 2 || !strings.Contains(res.Skipped[0].Reason, tt.want) {
				t.Errorf("want skip reason %q, got %d files, skipped %v", tt.want, len(res.Files), res.Skipped)
			}
		})
	}
}
