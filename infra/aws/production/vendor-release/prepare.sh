#!/usr/bin/env bash
# Only in an isolated hosted checkout. Preserve the deployed payment and job implementations.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
baseline=b1ec91b7472a00687181eb1956c0d3249aa11edb
base=3b979b9d5e87f23b14a0b5c03706caa07a93cb32
git fetch --no-tags --depth=1 origin "$baseline" "$base"
git diff "$base" HEAD -- apps/api/handlers/{approval.go,upload.go,kitchen_review_test.go} apps/api/services/kitchen_review.go apps/api/middleware/rbac.go apps/api/routes/routes.go > "$RUNNER_TEMP/changes.patch"
git restore --source="$baseline" --staged --worktree apps/api infra/aws/Dockerfile.api
git apply "$RUNNER_TEMP/changes.patch"
# Production predates the consolidated SQS sweep. This process only checks
# the durable kitchen review checkpoints and stops with the API context.
git apply infra/aws/production/vendor-release/clock.patch
