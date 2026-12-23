---
displayName: "Issue to PR"
worker: foreman
triggers:
  - provider: github
    event: issue_labeled
    filter:
      labels:
        in: [build-it]
---

Take the labeled issue #${{ github.event.issue.number }} through the blueprint.
