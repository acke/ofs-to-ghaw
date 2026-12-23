set -euo pipefail
{
  echo "## Next stage: $NEXT"
  echo
  echo "$QUESTIONS"
  echo "## What the stage reported"
  echo
  # Indent so that the text cannot format itself as part of this page.
  printf '%s\n' "$CONTEXT" | sed 's/^/    /'
} >> "$GITHUB_STEP_SUMMARY"

# GitHub creates a missing environment with no rules, which would approve itself.
for env in $ENVIRONMENTS; do
  reviewers=$(gh api "repos/$GITHUB_REPOSITORY/environments/$env" \
    --jq '[.protection_rules[]? | select(.type == "required_reviewers") | .reviewers[]?] | length') || reviewers=0
  if ! [ "$reviewers" -gt 0 ] 2>/dev/null; then
    echo "::error::Environment $env needs required reviewers. Add them under Settings > Environments."
    exit 1
  fi
done
