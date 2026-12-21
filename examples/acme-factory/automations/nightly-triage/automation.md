---
displayName: "Acme Nightly Issue Triage"
worker: foreman
triggers:
  - provider: schedule
    event: cron_fired
    schedule:
      cron: "0 6 * * 1-5"
      timezone: UTC
---

Review open untriaged issues from the last 24 hours and post a concise triage summary comment.
