#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/../../../.."
stage=$(mktemp -d)
trap 'find "$stage" -depth -delete' EXIT
cp "$here/Dockerfile" "$here/nginx.conf" "$stage/"
for site in web vendor-portal delivery-portal; do
  posthog=(); if [[ $site == web ]]; then posthog=(VITE_POSTHOG_KEY=phc_r5ckz2krfR22o73Bq842LHGn9gXLoAMdyFBdNLPqUp9Z VITE_POSTHOG_ENVIRONMENT=production); fi
  (cd "apps/$site"; env "${posthog[@]+"${posthog[@]}"}" VITE_MOCK_MODE=false VITE_BFF_URL='' VITE_API_URL=/api/v1 pnpm build)
  test -s "apps/$site/dist/index.html"
  cp -R "apps/$site/dist" "$stage/$site"
done
docker build --platform linux/arm64 -t fe3dr-web:production "$stage"
docker run --rm --user nginx --entrypoint sh fe3dr-web:production -ec '
  for app in customer vendor delivery; do
    test -r /srv/$app/index.html
    test -x /srv/$app/assets
    for asset in /srv/$app/assets/*.js; do test -r "$asset"; done
  done'
