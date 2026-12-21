package compiler

import "github.com/acke/ofs-to-ghaw/internal/ofs"

// CompileSafeOutputs produces least-privilege gh-aw `safe-outputs:` defaults
// based on OFS workerRole, then merges any explicit `x-gh-aw.safe-outputs`.
func CompileSafeOutputs(eff *ofs.EffectiveConfig, isPR bool, needsThreatEngine bool) map[string]any {
	so := map[string]any{
		"create-issue":            false,
		"report-failure-as-issue": false,
		"report-failed-jobs":      false,
		"noop":                    map[string]any{"report-as-issue": false},
		"report-incomplete":       map[string]any{"create-issue": false},
		"report-missing-tool":     map[string]any{"create-issue": false},
		"report-missing-data":     map[string]any{"create-issue": false},
	}

	threat := map[string]any{"report-as-issue": false}
	if needsThreatEngine {
		threat["engine"] = map[string]any{
			"id":    "claude",
			"model": "detection",
		}
	}
	so["threat-detection"] = threat

	role := "custom"
	if eff.Worker != nil && eff.Worker.WorkerRole != "" {
		role = eff.Worker.WorkerRole
	}

	// Only add role defaults if the user did not override safe-outputs explicitly.
	hasExplicitWrite := eff.XGhAw != nil && len(eff.XGhAw.SafeOutputs) > 0
	if !hasExplicitWrite {
		switch role {
		case "review":
			so["create-pull-request-review-comment"] = map[string]any{"max": 15}
			so["submit-pull-request-review"] = map[string]any{
				"max":            1,
				"allowed-events": []string{"COMMENT"},
			}
		case "triage":
			so["add-comment"] = map[string]any{"max": 1}
		case "implement":
			so["create-pull-request"] = map[string]any{
				"draft":             true,
				"max":               1,
				"if-no-changes":     "ignore",
				"fallback-as-issue": false,
				"auto-close-issue":  false,
				"protected-files":   "request-review",
			}
			if isPR {
				so["reply-to-pull-request-review-comment"] = map[string]any{"max": 25}
			}
		default:
			if isPR {
				so["add-comment"] = map[string]any{"max": 1}
			}
		}
	}

	if eff.XGhAw != nil {
		for k, v := range eff.XGhAw.SafeOutputs {
			so[k] = v
		}
	}

	return so
}

// NeedsEditTools reports whether the compiled safe-outputs write code to git.
func NeedsEditTools(safeOutputs map[string]any) bool {
	if _, ok := safeOutputs["create-pull-request"]; ok {
		return true
	}
	if _, ok := safeOutputs["push-to-pull-request-branch"]; ok {
		return true
	}
	return false
}
