---
displayName: "Acme Slack Digest"
worker: foreman
x-target: warp
x-gh-aw:
  enabled: false
triggers:
  - provider: schedule
    event: cron_fired
    schedule:
      cron: "0 7 * * 1"
---

Summarize last week's factory runs and post the digest to Slack.
