package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
	"gopkg.in/yaml.v3"
)

func TestHarnessAuth(t *testing.T) {
	const ref = "${{ secrets.TEAM_KEY }}"
	openAI := map[string]string{"CODEX_API_KEY": ref, "OPENAI_API_KEY": ref}
	anthropic := map[string]string{"ANTHROPIC_API_KEY": ref}
	secret := map[string]any{"source": "secret", "secretName": "TEAM_KEY"}
	tests := []struct {
		name, harness, model string
		auth                 map[string]any
		wantEnv              map[string]string
		wantWarning          bool
	}{
		{"claude", "claude-code", "", secret, anthropic, false},
		{"codex", "codex", "", secret, openAI, false},
		{"gemini", "gemini", "", secret, map[string]string{"GEMINI_API_KEY": ref}, false},
		{"copilot", "copilot", "", secret, map[string]string{"COPILOT_GITHUB_TOKEN": ref}, false},
		{"pi anthropic", "pi", "anthropic/claude-sonnet-4-5", secret, anthropic, false},
		{"pi openai", "pi", "openai/gpt-5", secret, openAI, false},
		{"pi fireworks keeps base url", "pi", "fireworks/glm", secret, map[string]string{
			"CODEX_API_KEY": ref, "OPENAI_API_KEY": ref, "OPENAI_BASE_URL": "https://api.fireworks.ai/inference/v1"}, false},
		{"pi unknown provider", "pi", "other/x", secret, nil, true},
		{"environment", "claude-code", "", map[string]any{"source": "environment"}, nil, false},
		{"secret without name", "claude-code", "", map[string]any{"source": "secret"}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := compiler.CompileEngine("a", &ofs.EffectiveConfig{
				Harness: &ofs.HarnessConfig{Type: tt.harness, Model: tt.model, Auth: tt.auth},
			}, "claude")
			env, _ := res.Engine["env"].(map[string]string)
			if !reflect.DeepEqual(env, tt.wantEnv) {
				t.Errorf("env: got %v, want %v", env, tt.wantEnv)
			}
			if _, ok := res.Engine["auth"]; ok {
				t.Error("OFS auth must not reach engine.auth")
			}
			if got := len(res.Diagnostics) > 0; got != tt.wantWarning {
				t.Errorf("warning: got %v, want %v", res.Diagnostics, tt.wantWarning)
			}
		})
	}
}

func TestNullAuthClearsInherited(t *testing.T) {
	var defaults ofs.WorkerDefaults
	if err := yaml.Unmarshal([]byte("harness: {type: claude-code, auth: {source: secret, secretName: K}}"), &defaults); err != nil {
		t.Fatal(err)
	}
	for src, wantAuth := range map[string]bool{
		"harness: {model: claude-opus}":             true,
		"harness: {model: claude-opus, auth: null}": false,
	} {
		var a ofs.Automation
		if err := yaml.Unmarshal([]byte(src), &a); err != nil {
			t.Fatal(err)
		}
		b := &ofs.FactoryBundle{Factory: ofs.Factory{WorkerDefaults: &defaults}}
		if got := len(b.ResolveAutomation(&a).Harness.Auth) > 0; got != wantAuth {
			t.Errorf("%s: auth present = %v, want %v", src, got, wantAuth)
		}
	}
}

func TestHarnessAuthPassesGhAwCompile(t *testing.T) {
	if err := exec.Command("gh", "aw", "version").Run(); err != nil {
		t.Skip("gh aw not installed")
	}
	tmp := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", tmp).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}
	b := &ofs.FactoryBundle{
		Factory: ofs.Factory{Name: "f", XGhAw: map[string]any{"enabled": true}, WorkerDefaults: &ofs.WorkerDefaults{Harness: &ofs.HarnessConfig{
			Type: "codex", Auth: map[string]any{"source": "secret", "secretName": "TEAM_KEY"},
		}}},
		Automations: map[string]*ofs.Automation{"a": {Slug: "a"}},
	}
	res, err := compiler.Compile(b, compiler.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(tmp, ".github", "workflows")
	if err := compiler.WriteFiles(dir, res.Files); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("gh", "aw", "compile", "a")
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gh aw compile: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.lock.yml")); err != nil {
		t.Error(err)
	}
}

func TestUnrecognisedModelWarns(t *testing.T) {
	for model, wantWarning := range map[string]bool{"claude-opus": false, "": false, "mystery-1": true} {
		res := compiler.CompileEngine("a", &ofs.EffectiveConfig{Model: model}, "claude")
		if got := len(res.Diagnostics) > 0; got != wantWarning {
			t.Errorf("model %q: diagnostics %v, want warning %v", model, res.Diagnostics, wantWarning)
		}
	}
}
