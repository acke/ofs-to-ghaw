package compiler

import (
	"fmt"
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
	if eff.XGhAw != nil && len(eff.XGhAw.Engine) > 0 {
		if _, hasID := eff.XGhAw.Engine["id"]; hasID {
			for k, v := range eff.XGhAw.Engine {
				res.Engine[k] = v
			}
			return res
		}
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
		engineID = inferEngineFromModel(model, defaultEngine)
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
	if eff.Harness != nil && len(eff.Harness.Auth) > 0 {
		res.Engine["auth"] = eff.Harness.Auth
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

	// Partial x-gh-aw.engine overrides (e.g. custom env for Doppler keys) merge on top.
	if eff.XGhAw != nil && len(eff.XGhAw.Engine) > 0 {
		for k, v := range eff.XGhAw.Engine {
			res.Engine[k] = v
		}
	}

	return res
}

func inferEngineFromModel(model, fallback string) string {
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
		return fallback
	}
}
