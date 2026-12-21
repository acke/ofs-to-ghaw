---
displayName: "Acme AI PR Review"
worker: reviewer
triggers:
  - provider: github
    event: pull_request_labeled
    filter:
      label: ai-review
---

Review the triggering pull request and post one non-blocking `COMMENT` review with inline findings.
