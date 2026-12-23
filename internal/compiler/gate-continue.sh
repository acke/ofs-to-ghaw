set -euo pipefail
answers=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/approvals" \
  --jq '.[] | "- \([.environments[].name] | join(", ")): \(.state) by \(.user.login). \(.comment)"')
gh workflow run "$WORKFLOW" --repo "$GITHUB_REPOSITORY" --ref "$GITHUB_REF_NAME" \
  -f context="$CONTEXT

Approval answers:
$answers"
