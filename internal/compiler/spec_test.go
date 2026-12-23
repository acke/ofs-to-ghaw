package compiler_test

import (
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

const specScorer = `---
name: S
workers: [reviewer]
labels: [{value: approve, score: 1.0, description: Ready to merge.}, {value: block, score: 0}]
passingScore: 0.8
---
Judge it.
`

// specFactory has a push automation for the foreman and a pull request one for the reviewer.
func specFactory(over map[string]string) map[string]string {
	files := map[string]string{
		"factory.yaml":                  "schemaVersion: \"0.2.0\"\nname: f\nrepositories: [{owner: a, name: b}]\nworkerDefaults: {harness: {type: claude-code, model: \"\"}}\nx-gh-aw: {enabled: true}\n",
		"workers/foreman/worker.md":     "---\nworkerRole: foreman\n---\nCoordinate.",
		"workers/reviewer/worker.md":    "---\nworkerRole: review\n---\nReview.",
		"automations/a/automation.md":   "---\ntriggers: [{provider: github, event: push, filter: {branches: [main]}}]\n---\nGo.",
		"automations/rev/automation.md": "---\nworker: reviewer\ntriggers: [{provider: github, event: pull_request_opened}]\n---\nGo.",
	}
	for name, content := range over {
		if strings.HasPrefix(content, "+") {
			content = files[name] + content[1:]
		}
		files[name] = content
	}
	return files
}

func TestSpecFeatures(t *testing.T) {
	const conditionalStart = `+blueprint:
  worker: foreman
  start: {to: [{stage: big, when: Large change.}, {stage: small, when: Small change.}]}
  stages:
    big: {worker: foreman, prompt: x, to: end}
    small: {worker: reviewer, prompt: x, to: end}
`
	schedule := func(cron string) string {
		return "---\ntriggers: [{provider: schedule, event: cron_fired, schedule: {name: n, cron: \"" + cron + "\"}}]\n---\nGo."
	}
	for name, tt := range map[string]struct {
		files map[string]string
		file  string // generated file to check
		want  []string
		not   []string
		diag  string // expected in a diagnostic
	}{
		"scorer labels": {
			files: map[string]string{"scorers/s/scorer.md": specScorer},
			file:  "scorer-s.md",
			want:  []string{"`approve` (score 1): Ready to merge.", "`block` (score 0)"},
		},
		"scorer runs only for its workers": {
			files: map[string]string{"scorers/s/scorer.md": specScorer},
			file:  "scorer-s.md",
			want:  []string{"- 'f: rev'"},
			not:   []string{"f: a"},
			diag:  "pull request",
		},
		"scorer runs only for its stages": {
			files: map[string]string{
				"factory.yaml":        conditionalStart,
				"scorers/s/scorer.md": strings.Replace(specScorer, "workers: [reviewer]", "stages: [big]", 1),
			},
			file: "scorer-s.md",
			want: []string{"- 'f: a'"},
			not:  []string{"f: rev"},
		},
		"scorer that matches nothing": {
			files: map[string]string{
				"scorers/s/scorer.md":           specScorer,
				"automations/rev/automation.md": "---\nworker: foreman\ntriggers: [{provider: github, event: push, filter: {branches: [main]}}]\n---\nGo.",
			},
			file: "scorer-s.md",
			not:  []string{"workflow_run"},
			diag: "only run by hand",
		},
		"sampling rate zero": {
			files: map[string]string{"scorers/s/scorer.md": strings.Replace(specScorer, "passingScore", "samplingRate: 0\npassingScore", 1)},
			file:  "scorer-s.md",
			not:   []string{"workflow_run"},
		},
		"partial sampling rate": {
			files: map[string]string{"scorers/s/scorer.md": strings.Replace(specScorer, "passingScore", "samplingRate: 10\npassingScore", 1)},
			file:  "scorer-s.md",
			diag:  "samplingRate",
		},
		"conditional start": {
			files: map[string]string{"factory.yaml": conditionalStart},
			file:  "a.md",
			want:  []string{"Start at `big` when Large change.", "Start at `small` when Small change."},
		},
		"empty network policy denies": {
			files: map[string]string{"factory.yaml": "+networkPolicy: {}\n"},
			file:  "a.md",
			want:  []string{"network: {}"},
		},
		"cron shorthand": {
			files: map[string]string{"automations/a/automation.md": schedule("@daily")},
			file:  "a.md",
			want:  []string{"cron: 0 0 * * *"},
		},
		"nested skill": {
			files: map[string]string{"skills/team/deep/SKILL.md": "---\nname: deep\n---\nDEEP"},
			file:  "a.md",
			want:  []string{"DEEP"},
		},
		"skill with other files": {
			files: map[string]string{"skills/x/SKILL.md": "Run scripts/a.sh", "skills/x/scripts/a.sh": "true"},
			file:  "a.md",
			diag:  "scripts/a.sh",
		},
		"empty setup command": {
			files: map[string]string{
				"factory.yaml":   "schemaVersion: \"0.2.0\"\nname: f\nrepositories: [{owner: a, name: b}]\nworkerDefaults: {runner: r}\nx-gh-aw: {enabled: true}\n",
				"runners/r.yaml": "platform: {linux: {dockerImage: x}}\nsetupCommands: [null, make]\n",
			},
			file: "a.md",
			want: []string{"run: make"},
			not:  []string{`run: ""`},
		},
		"benchmarks": {
			files: map[string]string{"benchmarks/s/suite.yaml": "name: s"},
			file:  "a.md",
			diag:  "benchmarks",
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := loadFactory(t, specFactory(tt.files))
			if issues := ofs.Validate(b); len(issues) > 0 {
				t.Errorf("valid factory has issues: %v", issues)
			}
			res, err := compiler.Compile(b, compiler.Options{DefaultEngine: "claude", IncludeScorers: true})
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{}
			for _, f := range res.Files {
				files[f.RelPath] = f.Content
			}
			got := files[tt.file]
			if got == "" {
				t.Fatalf("%s not generated", tt.file)
			}
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in:\n%s", want, got)
				}
			}
			for _, not := range tt.not {
				if strings.Contains(got, not) {
					t.Errorf("unwanted %q in:\n%s", not, got)
				}
			}
			var diags strings.Builder
			for _, d := range res.Diagnostics {
				diags.WriteString(d.String() + "\n")
			}
			if !strings.Contains(diags.String(), tt.diag) {
				t.Errorf("no diagnostic mentions %q:\n%s", tt.diag, diags.String())
			}
			ghAwCompile(t, files)
		})
	}
}

func TestSplitStagesConditionalStart(t *testing.T) {
	files := splitFactory(gatedStages)
	files["factory.yaml"] = strings.Replace(files["factory.yaml"], "start: {to: plan}",
		"start: {to: [{stage: plan, when: Unclear.}, {stage: unused, when: Trivial.}]}", 1)
	got, _ := compileFiles(t, loadFactory(t, files))
	if targets := strings.Join(dispatchTargets(t, got["all.md"]), " "); targets != "all-plan all-unused" {
		t.Errorf("first workflow may start %q", targets)
	}
	if got["all-unused.md"] == "" {
		t.Error("a stage reachable only from start was not generated")
	}
}

func TestCompileRejects(t *testing.T) {
	hook := "hooks: [{format: cursor, path: /x, strict: true}]\n"
	worker := "---\nworkerRole: foreman\n" + hook + "---\nCoordinate."
	for name, tt := range map[string]struct {
		files map[string]string
		want  string
	}{
		"worker hooks": {map[string]string{"workers/foreman/worker.md": worker}, "hooks"},
		"stage worker hooks": {map[string]string{
			"factory.yaml":               "+blueprint: {worker: foreman, start: {to: p}, stages: {p: {worker: reviewer, prompt: x, to: end}}}\n",
			"workers/reviewer/worker.md": "---\nworkerRole: review\n" + hook + "---\nReview.",
			// Not generated, so only the blueprint automation can fail.
			"automations/rev/automation.md": "---\nx-gh-aw: {enabled: false}\nworker: reviewer\ntriggers: [{provider: github, event: pull_request_opened}]\n---\nGo.",
		}, "hooks"},
		"factory hooks": {map[string]string{"factory.yaml": "+" + hook}, "hooks"},
		"@every": {map[string]string{
			"automations/a/automation.md": "---\ntriggers: [{provider: schedule, event: cron_fired, schedule: {cron: \"@every 5m\"}}]\n---\nGo.",
		}, "@every 5m"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := compiler.Compile(loadFactory(t, specFactory(tt.files)), compiler.Options{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want error containing %q, got %v", tt.want, err)
			}
		})
	}

	// An automation that is not generated keeps its hooks for the tool that runs it.
	files := specFactory(map[string]string{"workers/foreman/worker.md": worker})
	files["automations/a/automation.md"] = "---\nx-gh-aw: {enabled: false}\ntriggers: [{provider: github, event: push}]\n---\nGo."
	if _, err := compiler.Compile(loadFactory(t, files), compiler.Options{}); err != nil {
		t.Errorf("hooks of a skipped automation must not fail the compile: %v", err)
	}
}

func TestValidateReports(t *testing.T) {
	scorer := func(old, new string) map[string]string {
		return map[string]string{"scorers/s/scorer.md": strings.Replace(specScorer, old, new, 1)}
	}
	for name, tt := range map[string]struct {
		files    map[string]string
		severity string
		want     string
	}{
		"unknown key":       {map[string]string{"automations/rev/automation.md": "---\nwroker: reviewer\ntriggers: [{provider: github, event: push}]\n---\n"}, "warning", `"wroker"`},
		"unknown nested":    {map[string]string{"factory.yaml": "+networkPolicy: {allowHosts: [x]}\n"}, "warning", `"allowHosts"`},
		"worker extends":    {map[string]string{"workers/reviewer/worker.md": "---\nextends: shared/rev\n---\n"}, "error", "extends"},
		"scorer extends":    {scorer("name: S", "name: S\nextends: shared/s"), "error", "extends"},
		"imports":           {map[string]string{"imports/shared.yaml": "source: a/b"}, "error", "imports"},
		"one label":         {scorer(", {value: block, score: 0}", ""), "error", "at least 2"},
		"no failing label":  {scorer("score: 0}", "score: 0.9}"), "error", "below passingScore"},
		"duplicate label":   {scorer("value: block", "value: approve"), "error", "more than once"},
		"no target":         {scorer("workers: [reviewer]\n", ""), "error", "exactly one of"},
		"unknown stage":     {scorer("workers: [reviewer]", "stages: [nope]"), "error", `"nope"`},
		"stage and worker":  {map[string]string{"stages/p.md": "x", "automations/a/automation.md": "---\nstage: p\nworker: reviewer\ntriggers: [{provider: github, event: push}]\n---\n"}, "error", "cannot set worker"},
		"bad start in list": {map[string]string{"factory.yaml": "+blueprint: {worker: foreman, start: {to: [{stage: no, when: x}]}, stages: {p: {worker: foreman, prompt: x, to: end}}}\n"}, "error", `"no"`},
	} {
		t.Run(name, func(t *testing.T) {
			issues := ofs.Validate(loadUnchecked(t, specFactory(tt.files)))
			for _, i := range issues {
				if i.Severity == tt.severity && strings.Contains(i.Message, tt.want) {
					return
				}
			}
			t.Errorf("want %s containing %q, got %v", tt.severity, tt.want, issues)
		})
	}
	if issues := ofs.Validate(loadUnchecked(t, specFactory(map[string]string{"factory.yaml": "+x-mine: {a: 1}\n"}))); len(issues) > 0 {
		t.Errorf("x- keys must be allowed, got %v", issues)
	}
}
