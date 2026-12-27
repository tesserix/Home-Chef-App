#!/usr/bin/env bash
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
deployed=320dbb8d2c6ea1ccc6bbe9c5cc35ecd40b85f3d5
base=54b8895bd6646c06b1485b4f10733f4884d475b6
fix=1f96c31f4b22135a5c5107293e40fcf11b8856c1
git fetch --no-tags --depth=1 origin "$deployed" "$base" "$fix"
git diff --exit-code "$fix" HEAD -- apps/api apps/vendor-portal packages infra/aws/Dockerfile.api pnpm-lock.yaml

# Keep development-only onboarding, push diagnostics and their schema off
# production. MenuPage also has currency changes, so remove only its docket UI.
menu=apps/vendor-portal/src/features/menu/pages/MenuPage.tsx
git diff --name-only -z "$deployed" "$base" -- apps/api apps/vendor-portal infra/aws/Dockerfile.api ":(exclude)$menu" |
  git restore --source="$deployed" --worktree --staged --pathspec-from-file=- --pathspec-file-nul
sed -i '/AssistedSetup/d' "$menu"
test -f apps/api/database/migrations/runtime/202612280001_kitchen_rewards.sql
test ! -f apps/api/handlers/docket.go
git diff --exit-code "$deployed" -- apps/api/main.go apps/api/routes infra/aws/Dockerfile.api
