#!/usr/bin/env bash
# Keep the deployed payment, job and database code. Only apply the reviewed
# OCR API delta, without bundling pending portal or kitchen changes.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
baseline=b1ec91b7472a00687181eb1956c0d3249aa11edb
before=2a468dea279960b619ef5311c4db5e9d5e6f8cfb
ocr=44a55d0737a48abd4b1e54ae68cd31cf2ac833a9
git fetch --no-tags --depth=1 origin "$baseline" "$before" "$ocr"
git diff "$before" "$ocr" -- apps/api > "$RUNNER_TEMP/ocr.patch"
git restore --source="$baseline" --staged --worktree apps/api infra/aws/Dockerfile.api
git apply --index "$RUNNER_TEMP/ocr.patch"
git diff --exit-code "$baseline" -- apps/api/database apps/api/models apps/api/migrations
git diff --exit-code "$ocr" -- apps/api/services/ocr*.go apps/api/handlers/ocr*.go
