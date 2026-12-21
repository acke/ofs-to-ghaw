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
