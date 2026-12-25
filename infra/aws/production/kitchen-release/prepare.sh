#!/usr/bin/env bash
set -euo pipefail
# Reconstruct revision 19 first. Keep the production scheduler and payment paths.
bash infra/aws/production/retention/prepare.sh
before=3b979b9d5e87f23b14a0b5c03706caa07a93cb32
review=2a468dea279960b619ef5311c4db5e9d5e6f8cfb
base=5e01ea58eadc6f2c8eb32f2ac69dbf83c134e6dd
git fetch --no-tags --depth=1 origin "$before" "$review" "$base" 0da4197bb1d26179450a3bceea2ff591931a3ffa
git diff "$before" "$review" -- apps/api/handlers/{approval.go,upload.go,kitchen_review_test.go} apps/api/services/kitchen_review.go apps/api/middleware/rbac.go apps/api/routes/routes.go | git apply
git apply infra/aws/production/vendor-release/clock.patch
git diff "$base" 0da4197bb1d26179450a3bceea2ff591931a3ffa -- apps/api | git apply
git diff --exit-code b1ec91b7472a00687181eb1956c0d3249aa11edb -- apps/api/migrations apps/api/models ':!apps/api/models/kitchen_team.go'
git add -- apps/api/handlers/kitchen_team*.go apps/api/middleware/kitchen_team*.go apps/api/models/kitchen_team.go
git diff --exit-code HEAD -- apps/api/handlers/kitchen_team*.go apps/api/middleware/kitchen_team*.go apps/api/models/kitchen_team.go
git diff b1ec91b7472a00687181eb1956c0d3249aa11edb -- apps/api/database | grep '^+' | grep -v '^+++' | sed -E 's/^[+[:space:]]+//' > "$RUNNER_TEMP/schema"
printf '%s\n' '&models.KitchenMember{},' '&models.KitchenInvite{},' '&models.KitchenEvent{},' | diff -u - "$RUNNER_TEMP/schema"
