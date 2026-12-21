---
displayName: "Acme AI PR Autofix"
worker: autofix
triggers:
  - provider: github
    event: pull_request_labeled
    filter:
      label: ai-autofix
x-gh-aw:
  safe-outputs:
    push-to-pull-request-branch:
      target: triggering
      max: 1
      if-no-changes: ignore
      protected-files: request-review
      fallback-as-pull-request: true
    reply-to-pull-request-review-comment:
      max: 25
    add-comment:
      max: 1
---

Address unresolved review comments in a single-run loop (max 3 iterations) and push one verified commit
to the triggering PR branch.
