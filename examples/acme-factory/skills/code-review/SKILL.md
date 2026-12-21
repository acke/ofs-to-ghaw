---
name: code-review
description: Check changed files for correctness, error handling, and missing tests.
---

1. Read base-branch conventions before reading the diff.
2. Flag blocking defects (data loss, crashes, unhandled errors, security holes, untested new logic) first.
3. Prefix non-blocking suggestions with `nit:`.
