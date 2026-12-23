package ofs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Load parses an Open Factory Spec (v0.2.0) directory into a FactoryBundle,
// resolving any local `extends:` parent factories first.
func Load(rootDir string) (*FactoryBundle, error) {
	return loadWithVisited(rootDir, make(map[string]bool))
}

func loadWithVisited(rootDir string, visited map[string]bool) (*FactoryBundle, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve factory root: %w", err)
	}
	if visited[absRoot] {
		return nil, fmt.Errorf("cyclic extends detected involving %s", absRoot)
	}
	visited[absRoot] = true
	defer delete(visited, absRoot)

	b := &FactoryBundle{
		RootDir:     absRoot,
		Workers:     make(map[string]*Worker),
		Automations: make(map[string]*Automation),
		Runners:     make(map[string]*Runner),
		Webhooks:    make(map[string]*Webhook),
		Scorers:     make(map[string]*Scorer),
		Stages:      make(map[string]*StageFile),
		Skills:      make(map[string]*Skill),
	}

	factoryPath := filepath.Join(absRoot, "factory.yaml")
	rawFactory, err := os.ReadFile(factoryPath)
	if err != nil {
		return nil, fmt.Errorf("read factory.yaml: %w", err)
	}
	if err := decode(b, "factory.yaml", rawFactory, &b.Factory); err != nil {
		return nil, fmt.Errorf("parse factory.yaml: %w", err)
	}
	if fileExists(filepath.Join(absRoot, "imports")) {
		b.LoadIssues = append(b.LoadIssues, Issue{Severity: "error", Path: "imports/", Message: "imports of shared components are not supported"})
	}
	b.HasBenchmarks = fileExists(filepath.Join(absRoot, "benchmarks"))

	if err := loadSkillsDir(filepath.Join(absRoot, "skills"), b.Skills); err != nil {
		return nil, err
	}
	if err := loadWorkers(absRoot, b); err != nil {
		return nil, err
	}
	if err := loadAutomations(absRoot, b); err != nil {
		return nil, err
	}
	if err := loadRunners(absRoot, b); err != nil {
		return nil, err
	}
	if err := loadWebhooks(absRoot, b); err != nil {
		return nil, err
	}
	if err := loadScorers(absRoot, b); err != nil {
		return nil, err
	}
	if err := loadStages(absRoot, b); err != nil {
		return nil, err
	}
	if b.Factory.Blueprint != nil {
		if err := readStagePrompts(absRoot, b.Factory.Blueprint.Stages); err != nil {
			return nil, err
		}
	}

	extPaths, err := parseExtendsPaths(b.Factory.Extends)
	if err != nil {
		return nil, fmt.Errorf("factory.yaml extends: %w", err)
	}
	if len(extPaths) == 0 {
		return b, nil
	}

	var merged *FactoryBundle
	for _, rel := range extPaths {
		parentDir, err := resolveExtendsPath(absRoot, rel)
		if err != nil {
			return nil, fmt.Errorf("resolve extends %q: %w", rel, err)
		}
		parent, err := loadWithVisited(parentDir, visited)
		if err != nil {
			return nil, fmt.Errorf("load extended factory %q: %w", rel, err)
		}
		if merged == nil {
			merged = parent
		} else {
			merged = mergeBundles(merged, parent)
		}
	}
	return mergeBundles(merged, b), nil
}

var unknownField = regexp.MustCompile(`field (.+) not found in type`)

// decode parses YAML into out. A key the spec does not define is a warning, because a
// misspelled one would otherwise be ignored. Keys starting with x- are extensions.
func decode[T any](b *FactoryBundle, path string, data []byte, out *T) error {
	if err := yaml.Unmarshal(data, out); err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var typeErr *yaml.TypeError
	if !errors.As(dec.Decode(new(T)), &typeErr) {
		return nil
	}
	for _, msg := range typeErr.Errors {
		if m := unknownField.FindStringSubmatch(msg); m != nil && !strings.HasPrefix(m[1], "x-") {
			b.LoadIssues = append(b.LoadIssues, Issue{Severity: "warning", Path: path, Message: fmt.Sprintf("unknown key %q is ignored", m[1])})
		}
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ParseFrontmatter splits a Markdown file with optional leading YAML frontmatter.
func ParseFrontmatter(data []byte) (frontmatter []byte, body string, err error) {
	trimmed := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !bytes.HasPrefix(trimmed, []byte("---\n")) && !bytes.HasPrefix(trimmed, []byte("---\r\n")) {
		return nil, strings.TrimSpace(string(trimmed)), nil
	}

	lines := strings.Split(string(trimmed), "\n")
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return nil, "", fmt.Errorf("unterminated YAML frontmatter")
	}

	fm := strings.Join(lines[1:endIdx], "\n")
	rest := strings.TrimSpace(strings.Join(lines[endIdx+1:], "\n"))
	return []byte(fm), rest, nil
}

// loadSkillsDir finds SKILL.md files at any depth. A directory inside a skill belongs to it.
func loadSkillsDir(dir string, out map[string]*Skill) error {
	if !fileExists(dir) {
		return nil
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read skills dir %s: %w", dir, err)
		}
		skillPath := filepath.Join(path, "SKILL.md")
		if !d.IsDir() || path == dir || !fileExists(skillPath) {
			return nil
		}
		s, err := loadSkill(skillPath)
		if err != nil {
			return err
		}
		out[s.Name] = s
		return filepath.SkipDir
	})
}

func loadSkill(skillPath string) (*Skill, error) {
	data, err := os.ReadFile(skillPath)
	if err != nil {
		return nil, fmt.Errorf("read skill %s: %w", skillPath, err)
	}
	fm, body, err := ParseFrontmatter(data)
	if err != nil {
		return nil, fmt.Errorf("parse skill %s: %w", skillPath, err)
	}
	dir := filepath.Dir(skillPath)
	s := &Skill{Path: skillPath, Body: body}
	if err := yaml.Unmarshal(fm, s); err != nil {
		return nil, fmt.Errorf("unmarshal skill %s: %w", skillPath, err)
	}
	if s.Name == "" {
		s.Name = filepath.Base(dir)
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && path != skillPath {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			s.OtherFiles = append(s.OtherFiles, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list files of skill %s: %w", skillPath, err)
	}
	return s, nil
}

func loadWorkers(root string, b *FactoryBundle) error {
	dir := filepath.Join(root, "workers")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read workers dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		wPath := filepath.Join(dir, e.Name(), "worker.md")
		data, err := os.ReadFile(wPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("read worker %s: %w", wPath, err)
		}
		fm, body, err := ParseFrontmatter(data)
		if err != nil {
			return fmt.Errorf("parse worker %s: %w", wPath, err)
		}
		w := &Worker{
			Slug:   e.Name(),
			Path:   wPath,
			Body:   body,
			Skills: make(map[string]*Skill),
		}
		if len(fm) > 0 {
			if err := decode(b, "workers/"+e.Name()+"/worker.md", fm, w); err != nil {
				return fmt.Errorf("unmarshal worker %s: %w", wPath, err)
			}
		}
		if err := loadSkillsDir(filepath.Join(dir, e.Name(), "skills"), w.Skills); err != nil {
			return err
		}
		b.Workers[w.Slug] = w
	}
	return nil
}

func loadAutomations(root string, b *FactoryBundle) error {
	dir := filepath.Join(root, "automations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read automations dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		aPath := filepath.Join(dir, e.Name(), "automation.md")
		data, err := os.ReadFile(aPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("read automation %s: %w", aPath, err)
		}
		fm, body, err := ParseFrontmatter(data)
		if err != nil {
			return fmt.Errorf("parse automation %s: %w", aPath, err)
		}
		a := &Automation{Slug: e.Name(), Path: aPath, Body: body}
		if len(fm) > 0 {
			if err := decode(b, "automations/"+e.Name()+"/automation.md", fm, a); err != nil {
				return fmt.Errorf("unmarshal automation %s: %w", aPath, err)
			}
		}
		b.Automations[a.Slug] = a
	}
	return nil
}

func loadRunners(root string, b *FactoryBundle) error {
	dir := filepath.Join(root, "runners")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read runners dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		rPath := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(rPath)
		if err != nil {
			return fmt.Errorf("read runner %s: %w", rPath, err)
		}
		slug := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".yml")
		r := &Runner{Slug: slug, Path: rPath}
		if err := decode(b, "runners/"+e.Name(), data, r); err != nil {
			return fmt.Errorf("unmarshal runner %s: %w", rPath, err)
		}
		b.Runners[r.Slug] = r
	}
	return nil
}

func loadWebhooks(root string, b *FactoryBundle) error {
	dir := filepath.Join(root, "webhooks")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read webhooks dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		wPath := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(wPath)
		if err != nil {
			return fmt.Errorf("read webhook %s: %w", wPath, err)
		}
		slug := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".yml")
		wh := &Webhook{Slug: slug, Path: wPath}
		if err := decode(b, "webhooks/"+e.Name(), data, wh); err != nil {
			return fmt.Errorf("unmarshal webhook %s: %w", wPath, err)
		}
		b.Webhooks[wh.Slug] = wh
	}
	return nil
}

func loadScorers(root string, b *FactoryBundle) error {
	dir := filepath.Join(root, "scorers")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read scorers dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sPath := filepath.Join(dir, e.Name(), "scorer.md")
		data, err := os.ReadFile(sPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("read scorer %s: %w", sPath, err)
		}
		fm, body, err := ParseFrontmatter(data)
		if err != nil {
			return fmt.Errorf("parse scorer %s: %w", sPath, err)
		}
		sc := &Scorer{Slug: e.Name(), Path: sPath, Body: body}
		if len(fm) > 0 {
			if err := decode(b, "scorers/"+e.Name()+"/scorer.md", fm, sc); err != nil {
				return fmt.Errorf("unmarshal scorer %s: %w", sPath, err)
			}
		}
		b.Scorers[sc.Slug] = sc
	}
	return nil
}

func loadStages(root string, b *FactoryBundle) error {
	dir := filepath.Join(root, "stages")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read stages dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		sPath := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(sPath)
		if err != nil {
			return fmt.Errorf("read stage %s: %w", sPath, err)
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		b.Stages[name] = &StageFile{
			Name: name,
			Path: sPath,
			Body: strings.TrimSpace(string(data)),
		}
	}
	return nil
}

// readStagePrompts loads `prompt: { file }` references, which must stay inside the factory.
func readStagePrompts(root string, stages map[string]*BlueprintStage) error {
	for name, st := range stages {
		if st == nil {
			continue
		}
		if st.Prompt.File != "" {
			if !filepath.IsLocal(st.Prompt.File) {
				return fmt.Errorf("stage %s: prompt file %q must be inside the factory", name, st.Prompt.File)
			}
			data, err := os.ReadFile(filepath.Join(root, st.Prompt.File))
			if err != nil {
				return fmt.Errorf("stage %s: read prompt: %w", name, err)
			}
			st.Prompt.Text = strings.TrimSpace(string(data))
		}
		if err := readStagePrompts(root, st.Stages); err != nil {
			return err
		}
	}
	return nil
}

// Stage finds a blueprint stage at any depth, with the worker that runs it: its own, or
// that of the enclosing scope.
func (bp *Blueprint) Stage(name string) (*BlueprintStage, string) {
	if bp == nil {
		return nil, ""
	}
	return findStage(bp.Stages, name, bp.Worker)
}

func findStage(stages map[string]*BlueprintStage, name, scopeWorker string) (*BlueprintStage, string) {
	for key, st := range stages {
		if st == nil {
			continue
		}
		worker := scopeWorker
		if st.Worker != "" {
			worker = st.Worker
		}
		if key == name {
			return st, worker
		}
		if found, w := findStage(st.Stages, name, worker); found != nil {
			return found, w
		}
	}
	return nil, ""
}

// Foreman returns the unique worker with workerRole == "foreman", or nil if none.
func (b *FactoryBundle) Foreman() *Worker {
	for _, w := range b.Workers {
		if w.WorkerRole == "foreman" {
			return w
		}
	}
	return nil
}

// ResolveAutomation resolves OFS §4 inheritance (factory -> workerDefaults -> worker -> automation).
// A declared secrets or mcpServers value replaces the inherited one, and an empty value clears it.
func (b *FactoryBundle) ResolveAutomation(a *Automation) *EffectiveConfig {
	eff := &EffectiveConfig{}

	// 1. Factory top-level defaults
	eff.Secrets = b.Factory.Secrets
	eff.MCPServers = b.Factory.MCPServers
	if b.Factory.NetworkPolicy != nil {
		eff.NetworkPolicy = b.Factory.NetworkPolicy
	}
	eff.XGhAw = MergeGhAw(eff.XGhAw, b.Factory.XGhAw)

	// 2. workerDefaults (or legacy agentDefaults alias)
	wd := b.Factory.WorkerDefaults
	if wd == nil {
		wd = b.Factory.AgentDefaults
	}
	var runnerName string
	if wd != nil {
		eff.Model, eff.Harness = overrideModel(eff.Model, eff.Harness, wd.Model, wd.Harness)
		if wd.Runner != "" {
			runnerName = wd.Runner
		}
		if wd.Secrets != nil {
			eff.Secrets = wd.Secrets
		}
		if wd.MCPServers != nil {
			eff.MCPServers = wd.MCPServers
		}
		if wd.NetworkPolicy != nil {
			eff.NetworkPolicy = wd.NetworkPolicy
		}
		eff.Hooks = wd.Hooks
		eff.XGhAw = MergeGhAw(eff.XGhAw, wd.XGhAw)
	}

	// 3. Target worker, else the target stage's worker, else the foreman (OFS §5.4)
	wName := a.Worker
	if wName == "" && a.Stage != "" {
		_, wName = b.Factory.Blueprint.Stage(a.Stage)
	}
	var w *Worker
	if wName != "" {
		w = b.Workers[wName]
	} else {
		w = b.Foreman()
	}
	eff.Worker = w
	if w != nil {
		eff.Model, eff.Harness = overrideModel(eff.Model, eff.Harness, w.Model, w.Harness)
		if w.Runner != "" {
			runnerName = w.Runner
		}
		if w.Secrets != nil {
			eff.Secrets = w.Secrets
		}
		if w.MCPServers != nil {
			eff.MCPServers = w.MCPServers
		}
		if w.NetworkPolicy != nil {
			eff.NetworkPolicy = w.NetworkPolicy
		}
		if w.Hooks != nil {
			eff.Hooks = w.Hooks
		}
		eff.XGhAw = MergeGhAw(eff.XGhAw, w.XGhAw)
	}
	// A worker cannot remove factory-level hooks.
	eff.Hooks = slices.Concat(eff.Hooks, b.Factory.Hooks)

	// 4. Automation-level overrides
	eff.Model, eff.Harness = overrideModel(eff.Model, eff.Harness, a.Model, a.Harness)
	if a.Runner != "" {
		runnerName = a.Runner
	}
	if a.Secrets != nil {
		eff.Secrets = a.Secrets
	}
	if a.MCPServers != nil {
		eff.MCPServers = a.MCPServers
	}
	eff.XGhAw = MergeGhAw(eff.XGhAw, a.XGhAw)
	if w != nil {
		eff.RequiredRepos = union(eff.RequiredRepos, w.RequiredRepos)
	}
	eff.RequiredRepos = union(eff.RequiredRepos, a.RequiredRepos)

	if runnerName != "" {
		eff.Runner = b.Runners[runnerName]
		if eff.Runner != nil {
			eff.XGhAw = MergeGhAw(eff.XGhAw, eff.Runner.XGhAw)
		}
	}

	// 5. Skills precedence (OFS §4): worker skills override factory skills by name.
	skillMap := make(map[string]*Skill, len(b.Skills))
	for k, v := range b.Skills {
		skillMap[k] = v
	}
	if w != nil {
		for k, v := range w.Skills {
			skillMap[k] = v
		}
	}
	skillNames := make([]string, 0, len(skillMap))
	for k := range skillMap {
		skillNames = append(skillNames, k)
	}
	sort.Strings(skillNames)
	for _, k := range skillNames {
		eff.Skills = append(eff.Skills, skillMap[k])
	}

	return eff
}

// ResolveScorer resolves OFS §4 inheritance for a scorer (factory -> scorerDefaults -> scorer).
func (b *FactoryBundle) ResolveScorer(s *Scorer) *EffectiveConfig {
	eff := &EffectiveConfig{}
	eff.Secrets = b.Factory.Secrets
	eff.MCPServers = b.Factory.MCPServers
	if b.Factory.NetworkPolicy != nil {
		eff.NetworkPolicy = b.Factory.NetworkPolicy
	}
	eff.XGhAw = MergeGhAw(eff.XGhAw, b.Factory.XGhAw)

	var runnerName string
	if sd := b.Factory.ScorerDefaults; sd != nil {
		eff.Model, eff.Harness = overrideModel(eff.Model, eff.Harness, sd.Model, sd.Harness)
		if sd.Runner != "" {
			runnerName = sd.Runner
		}
		if sd.Secrets != nil {
			eff.Secrets = sd.Secrets
		}
		if sd.MCPServers != nil {
			eff.MCPServers = sd.MCPServers
		}
		eff.XGhAw = MergeGhAw(eff.XGhAw, sd.XGhAw)
	}

	eff.Model, eff.Harness = overrideModel(eff.Model, eff.Harness, s.Model, nil)
	if s.Runner != "" {
		runnerName = s.Runner
	}
	if s.Secrets != nil {
		eff.Secrets = s.Secrets
	}
	if s.MCPServers != nil {
		eff.MCPServers = s.MCPServers
	}
	eff.XGhAw = MergeGhAw(eff.XGhAw, s.XGhAw)

	if runnerName != "" {
		eff.Runner = b.Runners[runnerName]
		if eff.Runner != nil {
			eff.XGhAw = MergeGhAw(eff.XGhAw, eff.Runner.XGhAw)
		}
	}
	return eff
}

// union returns the distinct non-zero values of base followed by extra.
func union[T comparable](base, extra []T) []T {
	var zero T
	seen := make(map[T]bool, len(base)+len(extra))
	out := make([]T, 0, len(base)+len(extra))
	for _, list := range [][]T{base, extra} {
		for _, v := range list {
			if v != zero && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// overrideModel applies one level's model or harness to the inherited selection. They are
// mutually exclusive: model replaces an inherited harness, and harness an inherited model.
func overrideModel(model string, harness *HarnessConfig, overModel string, over *HarnessConfig) (string, *HarnessConfig) {
	if overModel != "" {
		return overModel, over
	}
	if over != nil {
		return "", mergeHarness(harness, over)
	}
	return model, harness
}

func mergeHarness(base, over *HarnessConfig) *HarnessConfig {
	if over == nil {
		return base
	}
	out := &HarnessConfig{}
	if base != nil {
		*out = *base
	}
	if over.Type != "" {
		if base != nil && base.Type != "" && !strings.EqualFold(base.Type, over.Type) {
			out = &HarnessConfig{}
		}
		out.Type = over.Type
	}
	if over.Model != "" {
		out.Model = over.Model
	}
	if over.ReasoningLevel != "" {
		out.ReasoningLevel = over.ReasoningLevel
	}
	if over.Auth != nil {
		out.Auth = over.Auth
	}
	return out
}

// MergeGhAw overlays one gh-aw frontmatter map on another without modifying either.
// Step lists, imports and protected-files append. Maps merge one level deep, except
// engine, environment and concurrency, which replace like every other value.
func MergeGhAw(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	maps.Copy(out, base)
	for k, v := range over {
		switch k {
		case "engine", "environment", "concurrency":
			out[k] = v
			continue
		case "imports", "pre-steps", "steps", "pre-agent-steps", "post-steps", "protected-files":
			b, okBase := out[k].([]any)
			o, okOver := v.([]any)
			if okBase && okOver {
				out[k] = slices.Concat(b, o)
				continue
			}
		}
		b, okBase := out[k].(map[string]any)
		o, okOver := v.(map[string]any)
		if okBase && okOver {
			merged := maps.Clone(b)
			maps.Copy(merged, o)
			out[k] = merged
			continue
		}
		out[k] = v
	}
	return out
}
