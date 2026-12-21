package ofs

import (
	"fmt"
	"path/filepath"
	"strings"
)

// parseExtendsPaths extracts local relative/absolute directory paths from an OFS `extends:` value.
// Accepts a single string, a list of strings/objects, or an object with a `path` key.
func parseExtendsPaths(raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	var out []string
	addPath := func(p string) error {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil
		}
		if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "git@") {
			return fmt.Errorf("remote extends %q is not supported; use a local directory path", p)
		}
		out = append(out, p)
		return nil
	}
	switch v := raw.(type) {
	case string:
		if err := addPath(v); err != nil {
			return nil, err
		}
	case []string:
		for _, s := range v {
			if err := addPath(s); err != nil {
				return nil, err
			}
		}
	case []any:
		for _, item := range v {
			switch elem := item.(type) {
			case string:
				if err := addPath(elem); err != nil {
					return nil, err
				}
			case map[string]any:
				if p, ok := elem["path"].(string); ok {
					if err := addPath(p); err != nil {
						return nil, err
					}
				} else {
					return nil, fmt.Errorf("extends object entry must contain a string 'path' field")
				}
			default:
				return nil, fmt.Errorf("unsupported extends entry type %T", item)
			}
		}
	case map[string]any:
		if p, ok := v["path"].(string); ok {
			if err := addPath(p); err != nil {
				return nil, err
			}
		} else {
			return nil, fmt.Errorf("extends object must contain a string 'path' field")
		}
	default:
		return nil, fmt.Errorf("unsupported extends type %T", raw)
	}
	return out, nil
}

// resolveExtendsPath resolves an extends path relative to baseDir.
func resolveExtendsPath(baseDir, ext string) (string, error) {
	if filepath.IsAbs(ext) {
		return filepath.Clean(ext), nil
	}
	return filepath.Abs(filepath.Join(baseDir, ext))
}

// mergeBundles merges child on top of base, returning a combined FactoryBundle.
func mergeBundles(base, child *FactoryBundle) *FactoryBundle {
	out := &FactoryBundle{
		RootDir:     child.RootDir,
		Factory:     mergeFactory(base.Factory, child.Factory),
		Workers:     make(map[string]*Worker, len(base.Workers)+len(child.Workers)),
		Automations: make(map[string]*Automation, len(base.Automations)+len(child.Automations)),
		Runners:     make(map[string]*Runner, len(base.Runners)+len(child.Runners)),
		Webhooks:    make(map[string]*Webhook, len(base.Webhooks)+len(child.Webhooks)),
		Scorers:     make(map[string]*Scorer, len(base.Scorers)+len(child.Scorers)),
		Stages:      make(map[string]*StageFile, len(base.Stages)+len(child.Stages)),
		Skills:      make(map[string]*Skill, len(base.Skills)+len(child.Skills)),
	}

	for k, v := range base.Skills {
		out.Skills[k] = v
	}
	for k, v := range child.Skills {
		out.Skills[k] = v
	}

	for k, v := range base.Workers {
		out.Workers[k] = cloneWorker(v)
	}
	for k, v := range child.Workers {
		if existing, ok := out.Workers[k]; ok {
			out.Workers[k] = mergeWorker(existing, v)
		} else {
			out.Workers[k] = cloneWorker(v)
		}
	}

	for k, v := range base.Automations {
		out.Automations[k] = cloneAutomation(v)
	}
	for k, v := range child.Automations {
		if existing, ok := out.Automations[k]; ok {
			out.Automations[k] = mergeAutomation(existing, v)
		} else {
			out.Automations[k] = cloneAutomation(v)
		}
	}

	for k, v := range base.Runners {
		out.Runners[k] = v
	}
	for k, v := range child.Runners {
		out.Runners[k] = v
	}

	for k, v := range base.Webhooks {
		out.Webhooks[k] = v
	}
	for k, v := range child.Webhooks {
		out.Webhooks[k] = v
	}

	for k, v := range base.Scorers {
		out.Scorers[k] = v
	}
	for k, v := range child.Scorers {
		out.Scorers[k] = v
	}

	for k, v := range base.Stages {
		out.Stages[k] = v
	}
	for k, v := range child.Stages {
		out.Stages[k] = v
	}

	return out
}

func mergeFactory(base, child Factory) Factory {
	out := base
	if child.SchemaVersion != "" {
		out.SchemaVersion = child.SchemaVersion
	}
	if child.Name != "" {
		out.Name = child.Name
	}
	if child.Description != "" {
		out.Description = child.Description
	}
	if len(child.CodeForges) > 0 {
		out.CodeForges = child.CodeForges
	}
	if len(child.Repositories) > 0 {
		out.Repositories = child.Repositories
	}
	out.Secrets = unionStrings(base.Secrets, child.Secrets)

	if len(base.MCPServers) > 0 || len(child.MCPServers) > 0 {
		out.MCPServers = make(map[string]MCPServerEntry, len(base.MCPServers)+len(child.MCPServers))
		mergeMCP(out.MCPServers, base.MCPServers)
		mergeMCP(out.MCPServers, child.MCPServers)
	}
	if len(base.Hooks) > 0 || len(child.Hooks) > 0 {
		out.Hooks = append(append([]HookSource{}, base.Hooks...), child.Hooks...)
	}
	out.NetworkPolicy = mergeNetworkPolicy(base.NetworkPolicy, child.NetworkPolicy)
	if len(base.CloudProviders) > 0 || len(child.CloudProviders) > 0 {
		out.CloudProviders = make(map[string]any, len(base.CloudProviders)+len(child.CloudProviders))
		for k, v := range base.CloudProviders {
			out.CloudProviders[k] = v
		}
		for k, v := range child.CloudProviders {
			out.CloudProviders[k] = v
		}
	}
	if len(base.Integrations) > 0 || len(child.Integrations) > 0 {
		out.Integrations = append(append([]Integration{}, base.Integrations...), child.Integrations...)
	}
	out.Extends = child.Extends
	out.WorkerDefaults = mergeWorkerDefaults(base.WorkerDefaults, child.WorkerDefaults)
	out.AgentDefaults = mergeWorkerDefaults(base.AgentDefaults, child.AgentDefaults)
	out.ScorerDefaults = mergeScorerDefaults(base.ScorerDefaults, child.ScorerDefaults)
	if child.Blueprint != nil {
		out.Blueprint = child.Blueprint
	}
	out.XGhAw = mergeGhAw(base.XGhAw, child.XGhAw)
	return out
}

func mergeNetworkPolicy(base, child *NetworkPolicy) *NetworkPolicy {
	if base == nil && child == nil {
		return nil
	}
	out := &NetworkPolicy{}
	if base != nil {
		out.AllowedHosts = unionStrings(out.AllowedHosts, base.AllowedHosts)
		out.DeniedHosts = unionStrings(out.DeniedHosts, base.DeniedHosts)
	}
	if child != nil {
		out.AllowedHosts = unionStrings(out.AllowedHosts, child.AllowedHosts)
		out.DeniedHosts = unionStrings(out.DeniedHosts, child.DeniedHosts)
	}
	return out
}

func mergeWorkerDefaults(base, child *WorkerDefaults) *WorkerDefaults {
	if base == nil && child == nil {
		return nil
	}
	out := &WorkerDefaults{}
	if base != nil {
		*out = *base
		if len(base.MCPServers) > 0 {
			out.MCPServers = make(map[string]MCPServerEntry, len(base.MCPServers))
			mergeMCP(out.MCPServers, base.MCPServers)
		}
	}
	if child == nil {
		return out
	}
	if child.Model != "" {
		out.Model = child.Model
	}
	out.Harness = mergeHarness(out.Harness, child.Harness)
	if child.Runner != "" {
		out.Runner = child.Runner
	}
	out.Secrets = unionStrings(out.Secrets, child.Secrets)
	if len(child.MCPServers) > 0 {
		if out.MCPServers == nil {
			out.MCPServers = make(map[string]MCPServerEntry, len(child.MCPServers))
		}
		mergeMCP(out.MCPServers, child.MCPServers)
	}
	out.NetworkPolicy = mergeNetworkPolicy(out.NetworkPolicy, child.NetworkPolicy)
	if len(child.Hooks) > 0 {
		out.Hooks = append(append([]HookSource{}, out.Hooks...), child.Hooks...)
	}
	out.XGhAw = mergeGhAw(out.XGhAw, child.XGhAw)
	return out
}

func mergeScorerDefaults(base, child *ScorerDefaults) *ScorerDefaults {
	if base == nil && child == nil {
		return nil
	}
	out := &ScorerDefaults{}
	if base != nil {
		*out = *base
		if len(base.MCPServers) > 0 {
			out.MCPServers = make(map[string]MCPServerEntry, len(base.MCPServers))
			mergeMCP(out.MCPServers, base.MCPServers)
		}
	}
	if child == nil {
		return out
	}
	if child.Model != "" {
		out.Model = child.Model
	}
	out.Harness = mergeHarness(out.Harness, child.Harness)
	if child.Runner != "" {
		out.Runner = child.Runner
	}
	out.Secrets = unionStrings(out.Secrets, child.Secrets)
	if len(child.MCPServers) > 0 {
		if out.MCPServers == nil {
			out.MCPServers = make(map[string]MCPServerEntry, len(child.MCPServers))
		}
		mergeMCP(out.MCPServers, child.MCPServers)
	}
	out.XGhAw = mergeGhAw(out.XGhAw, child.XGhAw)
	return out
}

func cloneWorker(w *Worker) *Worker {
	cp := *w
	cp.Skills = make(map[string]*Skill, len(w.Skills))
	for k, v := range w.Skills {
		cp.Skills[k] = v
	}
	return &cp
}

func mergeWorker(base, child *Worker) *Worker {
	out := cloneWorker(base)
	if child.Path != "" {
		out.Path = child.Path
	}
	if child.Description != "" {
		out.Description = child.Description
	}
	if child.WorkerRole != "" {
		out.WorkerRole = child.WorkerRole
	}
	if len(child.SpawnableBy) > 0 {
		out.SpawnableBy = child.SpawnableBy
	}
	if child.Model != "" {
		out.Model = child.Model
	}
	out.Harness = mergeHarness(out.Harness, child.Harness)
	if child.Runner != "" {
		out.Runner = child.Runner
	}
	out.Secrets = unionStrings(out.Secrets, child.Secrets)
	if len(child.MCPServers) > 0 {
		merged := make(map[string]MCPServerEntry, len(out.MCPServers)+len(child.MCPServers))
		mergeMCP(merged, out.MCPServers)
		mergeMCP(merged, child.MCPServers)
		out.MCPServers = merged
	}
	if len(child.RequiredRepos) > 0 {
		out.RequiredRepos = unionStrings(out.RequiredRepos, child.RequiredRepos)
	}
	if len(child.Hooks) > 0 {
		out.Hooks = append(append([]HookSource{}, out.Hooks...), child.Hooks...)
	}
	out.NetworkPolicy = mergeNetworkPolicy(out.NetworkPolicy, child.NetworkPolicy)
	out.XGhAw = mergeGhAw(out.XGhAw, child.XGhAw)
	for k, v := range child.Skills {
		out.Skills[k] = v
	}
	if child.Body != "" {
		if out.Body != "" {
			out.Body = child.Body + "\n\n" + out.Body
		} else {
			out.Body = child.Body
		}
	}
	return out
}

func cloneAutomation(a *Automation) *Automation {
	cp := *a
	return &cp
}

func mergeAutomation(base, child *Automation) *Automation {
	out := cloneAutomation(base)
	if child.Path != "" {
		out.Path = child.Path
	}
	if child.DisplayName != "" {
		out.DisplayName = child.DisplayName
	}
	if child.Enabled != nil {
		out.Enabled = child.Enabled
	}
	if child.Worker != "" {
		out.Worker = child.Worker
	}
	if child.Stage != "" {
		out.Stage = child.Stage
	}
	if child.Model != "" {
		out.Model = child.Model
	}
	out.Harness = mergeHarness(out.Harness, child.Harness)
	if child.Runner != "" {
		out.Runner = child.Runner
	}
	out.Secrets = unionStrings(out.Secrets, child.Secrets)
	if len(child.MCPServers) > 0 {
		merged := make(map[string]MCPServerEntry, len(out.MCPServers)+len(child.MCPServers))
		mergeMCP(merged, out.MCPServers)
		mergeMCP(merged, child.MCPServers)
		out.MCPServers = merged
	}
	if len(child.RequiredRepos) > 0 {
		out.RequiredRepos = unionStrings(out.RequiredRepos, child.RequiredRepos)
	}
	if len(child.Triggers) > 0 {
		out.Triggers = child.Triggers
	}
	out.XGhAw = mergeGhAw(out.XGhAw, child.XGhAw)
	if child.Body != "" {
		out.Body = child.Body
	}
	return out
}
