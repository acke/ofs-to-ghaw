---
name: safe-patching
description: Worker-scoped override for autofix patching guardrails (tests OFS §4 precedence).
---

1. Respect PR author replies on bot review comments as binding (`skip`).
2. Leave human-to-human review discussions untouched and open.
3. Iterate fix -> test -> self-review at most 3 times; never publish red code.
