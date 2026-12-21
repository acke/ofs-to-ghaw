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

	// Only add role defaults if the user did not declare explicit write safe-outputs.
	hasExplicitWrite := eff.XGhAw != nil && hasExplicitWriteOutput(eff.XGhAw.SafeOutputs)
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

// hasExplicitWriteOutput reports whether an x-gh-aw.safe-outputs map configures
// at least one actual write output (as opposed to housekeeping/auth settings
// like threat-detection, noop, github-app, or report-* toggles).
func hasExplicitWriteOutput(so map[string]any) bool {
	for k, v := range so {
		switch k {
		case "threat-detection", "noop", "github-app",
			"report-failure-as-issue", "report-failed-jobs",
			"report-incomplete", "report-missing-tool", "report-missing-data":
			continue
		case "create-issue":
			if b, ok := v.(bool); ok && !b {
				continue
			}
			return true
		default:
			return true
		}
	}
	return false
}
