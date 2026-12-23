---
name: pr-quality
description: LLM-as-a-judge scorer checking whether automated PR reviews and fixes were minimal and accurate.
workers:
  - reviewer
  - autofix
labels:
  - value: good
    score: 1.0
    description: Accurate, minimal, and backed by passing tests.
  - value: unproven
    score: 0.5
    description: Looks right, but tests or evidence are missing.
  - value: bad
    score: 0.0
    description: Wrong findings, unrelated changes, or a protected path touched.
passingScore: 0.8
---

Judge the run on:
1. Accuracy of findings or fixes (no fabricated line numbers or unrelated refactors).
2. Respect for author intent and protected paths.
3. Verification evidence (tests run and passing before publication).
