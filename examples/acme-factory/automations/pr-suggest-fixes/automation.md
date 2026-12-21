---
displayName: "Acme AI PR Suggest Fixes"
worker: autofix
triggers:
  - provider: github
    event: pull_request_labeled
    filter:
      label: ai-suggest-pr
x-gh-aw:
  safe-outputs:
    create-pull-request:
      draft: true
      allowed-base-branches: ["*"]
      stacked: true
      title-prefix: "[ai-autofix] "
      max: 1
      if-no-changes: ignore
      auto-close-issue: false
      fallback-as-issue: false
      protected-files: request-review
    reply-to-pull-request-review-comment:
      max: 25
    add-comment:
      max: 1
---

Address unresolved review comments in a single-run loop (max 3 iterations) and open a draft sub-PR
targeting the triggering PR's head branch.
