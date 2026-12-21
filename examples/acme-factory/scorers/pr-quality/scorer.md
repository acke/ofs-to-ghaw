---
name: pr-quality
description: LLM-as-a-judge scorer checking whether automated PR reviews and fixes were minimal and accurate.
workers:
  - reviewer
  - autofix
output: score
passingScore: 0.8
---

Score the run from 0.0 to 1.0 on:
1. Accuracy of findings or fixes (no fabricated line numbers or unrelated refactors).
2. Respect for author intent and protected paths.
3. Verification evidence (tests run and passing before publication).
