# ofs-to-ghaw

Compiler from [Open Factory Spec (v0.2.0)](https://github.com/warpdotdev/open-factory-spec) to [GitHub Agentic Workflows (`gh-aw`)](https://github.github.com/gh-aw/).

## Contract

### CLI
- `ofs-to-ghaw validate [--strict] [factory-dir]` — loads an OFS v0.2.0 directory and validates structural and cross-file invariants. Exit 0 on pass, 1 on error, 2 on bad flags.
- `ofs-to-ghaw compile [flags] [factory-dir]` — validates and emits `gh-aw` `.md` workflow files.
  - `--out DIR` (default `.github/workflows`): output directory.
  - `--default-engine ID` (default `claude`): fallback `gh-aw` engine (`claude`, `codex`, `copilot`, `gemini`, `pi`).
  - `--fork-guard` (default `true`): adds `github.event.pull_request.head.repo.full_name == github.repository` to PR workflows.
  - `--scorers` (default `false`): also compiles `scorers/<slug>/scorer.md` to `workflow_run` evaluation workflows.
  - `--prefix STR` (default `""`): filename prefix for generated `.md` files.
  - `--gh-aw-compile` (default `false`): invokes `gh aw compile` on generated workflows after writing.
  - `--strict` (default `false`): treat validation warnings as errors.
- `ofs-to-ghaw version` — prints CLI version.

### OFS v0.2.0 Support
- `factory.yaml`: `schemaVersion`, `name`, `description`, `extends` (local parent factory inheritance with deep merge of workers, skills, automations, and `x-gh-aw`), `repositories`, `secrets`, `mcpServers`, `hooks`, `networkPolicy`, `cloudProviders`, `workerDefaults` / `agentDefaults`, `scorerDefaults`, `blueprint`, `x-gh-aw`.
- Unknown keys warn, except `x-` keys. `extends` anywhere but `factory.yaml`, and `imports/`, are errors. `benchmarks/` is reported and not compiled.
- `hooks` that apply to a generated automation are an error, because `gh-aw` cannot run them.
- Skills are found at any depth. Only the `SKILL.md` text reaches the agent; other files in the skill warn.
- `workers/<name>/worker.md` + `workers/<name>/skills/<skill>/SKILL.md` (OFS §4 inheritance and skill shadowing over `skills/<skill>/SKILL.md`).
- `secrets` and `mcpServers`: the lowest level that declares one replaces the inherited value; `[]` or `{}` clears it, `null` inherits. This also holds for a factory that overlays another through `extends`.
- `model` and `harness` replace each other: a level that sets `model` drops the inherited `harness`, including its `auth`, and a level that sets `harness` drops an inherited `model`. `harness` over `harness` merges by field; a new `type` drops the rest. With only `model`, the engine comes from the model name; an unrecognised name warns and uses `--default-engine`.
- `automations/<name>/automation.md` (`enabled`, `worker`, `stage`, `model`, `harness`, `runner`, `secrets`, `mcpServers`, `triggers`, `x-gh-aw`).
- `factory.yaml` `blueprint` + `stages/<name>.md`: written into the prompt of automations that run as the blueprint's worker, including nested stages. One agent plays every stage. Gates are prompt text and are not enforced, and stages do not get their own worker; both warn. `prompt: { file }` must stay inside the factory. `extends` in a blueprint is an error. `start.to` can be one stage or a list of conditions.
- `x-gh-aw.split-stages: true` enforces the blueprint. It applies to automations that would otherwise get the whole blueprint in their prompt:
  - `<automation>.md` reacts to the trigger and starts the first stage. `<automation>-<stage>.md` runs each stage reachable from `start` as that stage's worker. Automation-level `x-gh-aw`, `model` and similar settings apply to the first file only.
  - For issue triggers, `<automation>.md` starts `<automation>-start.yml`, a plain workflow that starts the first stage. Do not let that agent start the stage directly: `gh-aw` passes the issue status along and the stage fails with "A mapping was not expected".
  - A stage with gates can only start `<automation>-<stage>-gate.yml`, a plain GitHub Actions workflow. It waits on one environment per gate, `gate-<stage>-<gate>`, then starts the stage the agent chose and passes on the approval comments. It fails if an environment has no required reviewers.
  - A split gate always asks, even if its `when` does not hold. Rejecting it ends the run. It holds back the next stage, not the gated stage's own safe outputs.
  - The compiler owns `safe-outputs.dispatch-workflow` in these files. An `x-gh-aw` value for it is dropped.
  - Nested stages, a stage without `to`, and an ungated stage that restarts itself are errors. A loop without a gate warns.
- An automation with `stage` gets that stage only, and runs as the stage's worker.
- `runners/<name>.yaml` (`setupCommands` → `steps`; a non-Linux `platform.os` is an error unless `x-gh-aw.runs-on` is set, because `gh-aw` only runs on Linux; other runner fields warn).
- Trigger `filter`: `repos` (all GitHub events), `label` / `labels` / `labels.in` (PR, issue, comment), `paths` (PR, push), `branches` (push, workflow run), `workflows` (workflow run), `webhook`. Any other filter warns. Filters apply per trigger: one trigger's filter never blocks another.
- Several triggers for `push`, `pull_request` or `workflow_run` share one filter block. A trigger that another one covers adds nothing. The rest may differ in their `if:` conditions (PR type, merged, labels, repos) or in one filter (`branches`, `paths` or `workflows`), which is then joined. A filter with a `!` pattern cannot be joined, so differing lists that contain one are an error. Anything else that differs is an error too, so no trigger is silently widened or narrowed. `x-gh-aw.on.<event>` replaces the block and lifts the error; the triggers' `if:` conditions still apply.
- A `workflow_run` trigger without `branches` counts as `main` and warns. Next to a trigger that names `workflows`, one without them is an error.
- A `push` trigger without `filter.branches` compiles to `branches: ["**"]` and `tags: ["**"]`, so it still runs on every ref. `gh-aw` rejects a `push` with no ref filter.
- `schedule.cron`: five fields, or a shorthand such as `@daily`, which is expanded. `@every` is an error.
- An empty `networkPolicy: {}` compiles to `network: {}`, plus the hosts of remote MCP servers.
- `networkPolicy.allowedHosts` → `network.allowed`, `deniedHosts` → `network.blocked`.
- `webhooks/<name>.yaml` (validated; external triggers compile to `repository_dispatch` + `workflow_dispatch`).
- `scorers/<slug>/scorer.md` (compiled when `--scorers` is set; `runner`, `mcpServers`, and the factory `networkPolicy` apply as they do for automations).
  - Runs after the workflows that match its `workers` or `stages`, or after all of them with `scopeMode: task`. With no match it can only run by hand, and warns.
  - Only runs on `main` trigger it, because `gh-aw` requires named branches. Pull request runs are not scored unless `x-gh-aw.on` adds branches; this warns.
  - `samplingRate: 0` turns off automatic runs. Other values below 100 warn and score every run.
  - Needs exactly one target, a `passingScore`, and at least two `labels` with scores on both sides of it.
- Target selection: an automation or scorer is generated only if its resolved `x-gh-aw.enabled` is `true`. Other `x-gh-aw` keys do not opt it in. Scorers also need `--scorers`.
  - `x-target: <name>` on an automation or scorer names what runs it instead. It is only reported; it does not affect generation.
  - `compile` prints every skipped item with its reason. It does not delete a workflow generated earlier, but says if one is still in `--out`. Skipping never fails, even with `--strict`.
- `x-gh-aw:` extension key (valid per OFS `^x-` patternProperties): takes any `gh-aw` frontmatter key and passes it through unchecked; `gh aw compile` validates it. `enabled` (bool), `fork-guard` (bool), `split-stages` (bool) and `protected-files` (list) configure this compiler and are not emitted.
  - Read from `factory.yaml`, `workerDefaults` / `scorerDefaults`, worker, automation or scorer, and its runner. Later layers win, and the result is merged over the compiled frontmatter. Scorers inherit the factory-level block. It is not read inside `harness` or `triggers`.
  - Maps merge one level deep. `imports`, `pre-steps`, `steps`, `pre-agent-steps`, `post-steps` and `protected-files` append. `engine`, `environment`, `concurrency` and all other values replace, so `network.allowed` replaces the compiled host list and `if` replaces the compiled filters and fork guard. An `engine` without `id` merges over the compiled engine.
- `harness.auth`: `source: secret` sets the engine's API key variables in `engine.env` to `${{ secrets.<secretName> }}`; `source: environment` uses gh-aw's default secrets; `null` clears inherited auth. Auth without `source` passes through to `engine.auth` (gh-aw's OIDC form). Auth that cannot be applied warns.

### File Layout
- `cmd/ofs-to-ghaw/main.go` — CLI entry point.
- `internal/ofs/` — OFS v0.2.0 types, directory loader, §4 inheritance resolver, and invariant validator.
- `internal/compiler/` — trigger, engine, safe-output, and `gh-aw` markdown compiler.
- `examples/acme-factory/` — complete OFS v0.2.0 example verified end-to-end with `gh aw compile`.

## Before you push
When asked to push or open a PR (drafts too), first review what would go out, against the target branch:
- Performance: find which performance tool applies and run it. With none, look for growing loops, repeated calls, missing limits.
- Security: review input handling, permissions, secrets, new endpoints.
- Docs: what is now wrong or missing? Offer to update it.
- Observability: which logs, metrics or errors are needed to see in production that it works?
- Tests: what to run, in which environments, with what config (VDC for example). Offer to write the test spec.
- PR split: can it be smaller PRs, by environment or change type?
- Feature flag: should it be behind one?
Read past the diff: what the change relies on (permissions, wiring, config, docs) and what it does to what already exists.
Report only what is relevant or missing, one line each: the file, what goes wrong, what to do. No passed or N/A lines.
Ask whether to address it before you push. If nothing is missing, push. Add no checklist to the PR.
Follow this repo's own rules for PRs, testing and deployment.
