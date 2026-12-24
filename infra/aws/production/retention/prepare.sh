#!/usr/bin/env bash
set -euo pipefail
bash infra/aws/production/ocr-release/prepare.sh
git restore --source=HEAD --staged --worktree apps/api/services/account_lifecycle{,_test}.go
