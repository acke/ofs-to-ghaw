# ofs-to-ghaw

Compile [Open Factory Spec (v0.2.0)](https://github.com/warpdotdev/open-factory-spec) software factory definitions into [GitHub Agentic Workflows (`gh-aw`)](https://github.github.com/gh-aw/) markdown files ready for `gh aw compile`.

## Install

```bash
go install github.com/acke/ofs-to-ghaw/cmd/ofs-to-ghaw@latest
```

Or build from source:

```bash
go build -o ofs-to-ghaw ./cmd/ofs-to-ghaw
```

## Quickstart

Validate an Open Factory Spec directory:

```bash
ofs-to-ghaw validate ./examples/acme-factory
```

Compile to `.github/workflows/*.md` (and optionally chain `gh aw compile` to emit `.lock.yml`):

```bash
ofs-to-ghaw compile --out .github/workflows --scorers ./examples/acme-factory
# or in one step if `gh aw` is installed:
ofs-to-ghaw compile --out .github/workflows --scorers --gh-aw-compile ./examples/acme-factory
```

Print the CLI version with `ofs-to-ghaw version`.

## Choosing what to generate

A factory can hold automations that other tools run, so nothing is generated until you opt in:

```yaml
x-gh-aw:
  enabled: true
```

Set it on one automation or scorer, or in `factory.yaml` to include everything and `enabled: false` on the exceptions. Use `x-target: <name>` to record what runs an automation instead. `compile` lists everything it skipped:

```text
skipped 2:
  automation slack-digest: x-target: warp
  automation triage: no target. Set x-gh-aw.enabled: true to generate it, or x-target to name what runs it
```

## Blueprint stages and gates

By default one agent gets the whole blueprint as prompt text, and nothing enforces its gates. To run each stage as its own workflow, with real approvals:

```yaml
x-gh-aw:
  split-stages: true
```

Each stage then uses its own worker's model, skills and permissions. A gate becomes a GitHub Actions workflow that waits for approval before the next stage starts.

1. In Settings > Environments, create the environments that `compile` lists, such as `gate-plan-signoff`, and add required reviewers. The gate fails without them. Check that your GitHub plan has required reviewers for private repositories.
2. To approve, open the waiting run. Its summary shows what the stage reported. Your approval comment goes to the next stage. Rejecting stops the work.

A gate always asks, even if its `when` does not hold. It does not hold back what the stage itself produced, such as a comment or a draft pull request. See [`examples/gated-stages`](examples/gated-stages).

## OFS v0.2.0 → `gh-aw` Mapping

| Open Factory Spec (v0.2.0) | GitHub Agentic Workflows (`gh-aw`) |
|---|---|
| `automations/<name>/automation.md` | `.github/workflows/<prefix><name>.md` |
| `triggers`: `github/pull_request_labeled` (`filter.labels.in` or `filter.label`) | `on: label_command: { name, events: [pull_request] }` |
| `triggers`: `github/pull_request_*`, `issue_*`, `push`, `release_published`, `workflow_run_completed` | Native GitHub Actions `on:` events + root `if:` guards |
| `triggers`: `schedule/cron_fired` | `on: schedule: [{ cron, timezone }]` |
| `triggers`: `webhook`, `linear`, `jira`, `slack` | `on: repository_dispatch` + `workflow_dispatch` (with diagnostic) |
| `workerDefaults` → `worker.md` → `automation.md` | OFS §4 inheritance resolution |
| `harness` / `model` (`claude-code`, `codex`, `copilot`, `gemini`, `pi`) | `engine: { id, model, ... }` (`oz` falls back to `--default-engine` with warning) |
| `harness.auth` (`source: secret`, `secretName`) | `engine.env: { <API key variable>: ${{ secrets.<secretName> }} }` |
| `workerRole` (`review`, `triage`, `implement`, `foreman`, ...) | Least-privilege `safe-outputs:` defaults (`protected-files: request-review`) |
| `skills/` + `workers/<name>/skills/` | Bundled into prompt with OFS §4 precedence (worker overrides factory) |
| `factory.yaml` `blueprint` + `stages/<name>.md` | Prompt text for one agent. Gates are not enforced, which warns. `x-gh-aw.split-stages` enforces them |
| `runners/<name>.yaml` (`setupCommands`) | `steps:` |
| `networkPolicy.allowedHosts` + remote `mcpServers` | `network: { allowed: [defaults, ...] }` |
| `networkPolicy.deniedHosts` | `network: { blocked: [...] }` |
| `mcpServers` (HTTP/HTTPS & stdio) | `mcp-servers:` |
| `scorers/<slug>/scorer.md` (`--scorers`) | `.github/workflows/<prefix>scorer-<slug>.md` (`on: workflow_run` + `workflow_dispatch`) |
| `x-gh-aw:` (valid OFS `^x-` extension) | Any `gh-aw` frontmatter key, merged over the compiled output. Compiler-only keys: `enabled`, `split-stages`, `fork-guard`, `protected-files` |

## Lossy / Non-Native Features

Features with no direct `gh-aw` equivalent are never silently ignored — the compiler emits clear diagnostics:
- `harness.type: oz` → falls back to `--default-engine` (`claude`) with a warning.
- Trigger filters other than `repos`, `label`/`labels`, `paths`, `branches`, `workflows` and `webhook` on the events that support them → warning, because the workflow then fires more often than declared.
- `harness.auth` with a secret for an engine and model whose key variable is unknown → warning, not applied.
- `harness.reasoningLevel`, `secrets`, `requiredRepos`, runner `platform.arch`, `platform.linux`, `platform.mac`, `instanceShape` and `capabilities` → warning, not applied.
- `platform.os: macos` or `windows` → error, because `gh-aw` only runs on Linux. `x-gh-aw.runs-on` overrides it.
- `hooks` → error, because `gh-aw` cannot run them. Remove them or skip the automation.
- `imports/` and `extends` outside `factory.yaml` → error.
- `@every` schedules → error. Other shorthands such as `@daily` are expanded.
- Skill files other than `SKILL.md` → warning, because the agent does not get them.
- Scorers only score runs on `main` by default → warning for pull request automations. A partial `samplingRate` also warns and scores every run.
- `benchmarks/` → not compiled.
- External triggers (`webhook`, `linear`, `jira`, `slack`) → compiled to `repository_dispatch` + `workflow_dispatch` with setup guidance.

## Testing

```bash
go vet ./...
go test -v ./...
```

When `gh` and the `github/gh-aw` extension are installed, `TestEndToEndGhAwCompile` compiles `examples/acme-factory` and runs `gh aw compile` on all generated workflows to verify `.lock.yml` generation.

## License

MIT
