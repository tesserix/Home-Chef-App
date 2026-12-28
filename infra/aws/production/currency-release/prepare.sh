#!/usr/bin/env bash
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
# Revision 39 already includes the onboarding release. Require the tested
# referral source tree intact, including the running agent integration.
fix=2c4b8babe7ca6ecce4e0167fb9a1e53ccda52e62
git fetch --no-tags --depth=1 origin "$fix"
git diff --exit-code "$fix" HEAD -- apps/api apps/vendor-portal packages infra/aws/Dockerfile.api pnpm-lock.yaml
test -f apps/api/services/chef_referral_months.go
test -f apps/api/handlers/docket.go
