---
displayName: "Acme Webhook Alert Investigation"
worker: foreman
triggers:
  - provider: webhook
    event: received
    filter:
      webhook: pager
---

Investigate the alert payload from `github.event.client_payload` and summarize the likely root cause.
