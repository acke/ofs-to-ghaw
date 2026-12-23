package compiler

import (
	"fmt"
	"maps"
	"strings"

	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

// EngineResult holds the compiled gh-aw `engine:` block, any extra allowed network
// hosts required by the engine, and diagnostics.
type EngineResult struct {
	Engine       map[string]any
	ExtraHosts   []string
	Diagnostics  []Diagnostic
	NeedsThreatE bool
}

// CompileEngine maps OFS harness/model configuration to a gh-aw `engine:` block.
func CompileEngine(source string, eff *ofs.EffectiveConfig, defaultEngine string) EngineResult {
	res := EngineResult{
		Engine: make(map[string]any),
	}
	if defaultEngine == "" {
		defaultEngine = "claude"
	}

	// Full x-gh-aw.engine override (when it declares its own id) wins completely.
	override, _ := eff.XGhAw["engine"].(map[string]any)
	if id, ok := eff.XGhAw["engine"].(string); ok {
		override = map[string]any{"id": id}
	}
	if _, hasID := override["id"]; hasID {
		maps.Copy(res.Engine, override)
		return res
	}

	harnessType := ""
	model := eff.Model
	if eff.Harness != nil {
		harnessType = strings.ToLower(strings.TrimSpace(eff.Harness.Type))
		if eff.Harness.Model != "" {
			model = eff.Harness.Model
		}
	}

	engineID := ""
	switch harnessType {
	case "claude-code", "claude":
		engineID = "claude"
	case "codex":
		engineID = "codex"
	case "copilot":
		engineID = "copilot"
	case "gemini":
		engineID = "gemini"
	case "pi":
		engineID = "pi"
	case "oz":
		engineID = defaultEngine
		res.Diagnostics = append(res.Diagnostics, Diagnostic{
			Level:   "warning",
			Source:  source,
			Message: fmt.Sprintf("OFS harness %q is Warp-native and not supported by gh-aw; mapped to engine %q", harnessType, engineID),
		})
	case "":
		engineID = inferEngineFromModel(model)
		if engineID == "" {
			engineID = defaultEngine
			if model != "" {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Level:   "warning",
					Source:  source,
					Message: fmt.Sprintf("cannot tell which engine runs model %q; using %q. Set harness.type to choose one", model, engineID),
				})
			}
		}
	default:
		engineID = defaultEngine
		res.Diagnostics = append(res.Diagnostics, Diagnostic{
			Level:   "warning",
			Source:  source,
			Message: fmt.Sprintf("unknown OFS harness %q; falling back to gh-aw engine %q", harnessType, engineID),
		})
	}

	res.Engine["id"] = engineID
	if model != "" {
		res.Engine["model"] = model
	}
	// OpenAI-compatible Fireworks models on Pi require base URL + network host.
	if engineID == "pi" && strings.HasPrefix(model, "fireworks/") {
		res.Engine["model-provider"] = "openai"
		res.Engine["model-catalog"] = false
		res.Engine["env"] = map[string]string{
			"OPENAI_BASE_URL": "https://api.fireworks.ai/inference/v1",
			"CODEX_API_KEY":   "${{ secrets.FIREWORKS_API_KEY }}",
			"OPENAI_API_KEY":  "${{ secrets.FIREWORKS_API_KEY }}",
		}
		res.ExtraHosts = append(res.ExtraHosts, "api.fireworks.ai")
		res.NeedsThreatE = true
	}

	if eff.Harness != nil && len(eff.Harness.Auth) > 0 {
		if msg := applyAuth(res.Engine, eff.Harness.Auth, model); msg != "" {
			res.Diagnostics = append(res.Diagnostics, Diagnostic{Level: "warning", Source: source, Message: msg})
		}
	}

	// Partial x-gh-aw.engine overrides (e.g. custom env for Doppler keys) merge on top.
	maps.Copy(res.Engine, override)

	return res
}

// applyAuth maps OFS harness.auth onto the engine. A named secret becomes the engine's
// credential variables; "environment" keeps gh-aw's default secrets. Auth without an OFS
// source is gh-aw's own engine.auth form. It returns a warning when auth is not applied.
func applyAuth(engine, auth map[string]any, model string) string {
	source, hasSource := auth["source"]
	if !hasSource {
		engine["auth"] = auth
		return ""
	}
	if source == "environment" {
		return ""
	}
	secret, _ := auth["secretName"].(string)
	if source != "secret" || secret == "" {
		return "harness.auth is not applied: it needs source: environment, or source: secret with a secretName"
	}
	vars := credentialVars(engine["id"], model)
	if vars == nil {
		return fmt.Sprintf("harness.auth secret %q is not applied: no known credential variable for engine %v with model %q; set x-gh-aw.engine.env", secret, engine["id"], model)
	}
	env, _ := engine["env"].(map[string]string)
	if env == nil {
		env = make(map[string]string, len(vars))
	}
	for _, v := range vars {
		env[v] = "${{ secrets." + secret + " }}"
	}
	engine["env"] = env
	return ""
}

// credentialVars names the variables gh-aw reads an engine's API key from. Codex reads
// both of its variables, so setting one would leave the other on the default secret.
func credentialVars(engine any, model string) []string {
	openAI := []string{"CODEX_API_KEY", "OPENAI_API_KEY"}
	switch engine {
	case "claude":
		return []string{"ANTHROPIC_API_KEY"}
	case "codex":
		return openAI
	case "gemini":
		return []string{"GEMINI_API_KEY"}
	case "copilot":
		return []string{"COPILOT_GITHUB_TOKEN"}
	case "pi":
		// Pi picks its credential from the model's provider prefix.
		switch provider, _, _ := strings.Cut(model, "/"); provider {
		case "anthropic":
			return []string{"ANTHROPIC_API_KEY"}
		case "openai", "codex", "fireworks":
			return openAI
		}
	}
	return nil
}

// inferEngineFromModel returns the engine for a model name, or "" if it is not recognised.
func inferEngineFromModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(m, "claude"):
		return "claude"
	case strings.Contains(m, "gpt-") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.Contains(m, "codex"):
		return "codex"
	case strings.Contains(m, "gemini"):
		return "gemini"
	case strings.HasPrefix(m, "fireworks/"):
		return "pi"
	default:
		return ""
	}
}
