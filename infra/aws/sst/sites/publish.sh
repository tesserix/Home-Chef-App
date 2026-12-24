#!/usr/bin/env bash
# Publish immutable files first. Retain previous chunks for open browser tabs.
set -euo pipefail
cd "$(dirname "$0")/../../../.."
export AWS_REGION=ap-south-1
account=838547582458
[[ "$(aws sts get-caller-identity --query Account --output text)" == "$account" ]]
bucket=fe3dr-production-portals-$account
aws s3api head-bucket --bucket "$bucket" --expected-bucket-owner "$account"
for site in web vendor-portal delivery-portal; do
  case "$site" in
    web) host=fe3dr.com ;;
    vendor-portal) host=vendors.fe3dr.com ;;
    delivery-portal) host=delivery.fe3dr.com ;;
  esac
  posthog=(); if [[ $site == web ]]; then posthog=(VITE_POSTHOG_KEY=phc_r5ckz2krfR22o73Bq842LHGn9gXLoAMdyFBdNLPqUp9Z VITE_POSTHOG_ENVIRONMENT=production); fi
  (cd "apps/$site"; env "${posthog[@]+"${posthog[@]}"}" VITE_MOCK_MODE=false VITE_BFF_URL='' VITE_API_URL=/api/v1 pnpm build)
  src="apps/$site/dist"
  dest="s3://$bucket/$host"
  test -s "$src/index.html"
  test -z "$(find "$src" \( -name '*.map' -o -name '.*' -o -type l \) -print -quit)"
  aws s3 sync "$src/assets/" "$dest/assets/" --cache-control 'public,max-age=31536000,immutable' --only-show-errors --no-follow-symlinks
  aws s3 cp "$src/" "$dest/" --recursive --exclude 'assets/*' --exclude index.html --cache-control no-cache --only-show-errors --no-follow-symlinks
  aws s3 cp "$src/index.html" "$dest/index.html" --cache-control no-store --content-type text/html --only-show-errors
done
