package compiler_test

import (
	"strings"
	"testing"
)

func TestOnOverrideReplacesTriggersThatCannotBeMerged(t *testing.T) {
	trigger := "triggers: [{provider: github, event: push, filter: {branches: [main]}}, {provider: github, event: push, filter: {paths: [a/**]}}]"
	for name, split := range map[string]string{"one file": "false", "split stages": "true"} {
		t.Run(name, func(t *testing.T) {
			b := loadFactory(t, map[string]string{
				"factory.yaml": "schemaVersion: \"0.2.0\"\nname: f\nrepositories: [{owner: a, name: b}]\nx-gh-aw: {enabled: true}\n" +
					"blueprint:\n  worker: foreman\n  start: {to: plan}\n  stages:\n    plan: {worker: foreman, prompt: x, to: end}\n",
				"workers/foreman/worker.md":   "---\nworkerRole: foreman\n---\n",
				"automations/a/automation.md": "---\nx-gh-aw: {split-stages: " + split + ", on: {push: {branches: [dev]}}}\n" + trigger + "\n---\nGo.",
			})
			files, _ := compileFiles(t, b)
			if got := files["a.md"]; !strings.Contains(got, "branches:\n      - dev") || strings.Contains(got, "workflow_dispatch") {
				t.Errorf("want the overridden push only:\n%s", got)
			}
		})
	}
}
