---
description: Implements verified fixes for unresolved PR review comments in a bounded 3-iteration loop.
workerRole: implement
---

Address only unresolved review comments classified as fix. Run targeted unit tests and linters after
each edit, iterate at most 3 times inside the sandbox, and never publish a failing build.
