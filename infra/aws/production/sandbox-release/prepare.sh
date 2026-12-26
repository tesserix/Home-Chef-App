#!/usr/bin/env bash
set -euo pipefail
base=c6ba7f4fc556f1ba8fe46c9c4d69c1138f80f027
git fetch --no-tags --depth=1 origin "$base"
git diff "$base" HEAD -- apps/api/database/database.go apps/api/routes/routes.go apps/api/handlers/stripe_connect.go > "$RUNNER_TEMP/sandbox.patch"
bash infra/aws/production/weekly-release/prepare.sh
git apply "$RUNNER_TEMP/sandbox.patch"
git restore --source=HEAD --worktree apps/api/models/stripe_sandbox.go apps/api/services/stripe_sandbox.go apps/api/handlers/stripe_sandbox{,_test,_pg_test}.go
