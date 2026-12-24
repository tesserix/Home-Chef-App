#!/usr/bin/env bash
set -euo pipefail
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
bucket=fe3dr-production-portals-838547582458
fn=fe3dr-production-sites
etag=ETVPDKIKX0DER
for stage in DEVELOPMENT LIVE; do
  [[ $(aws cloudfront describe-function --name "$fn" --stage "$stage" --query ETag --output text) == "$etag" ]]
done
test -s site/index.html
test -z "$(find site \( -name '*.map' -o -name '.*' -o -type l \) -print -quit)"
for page in privacy terms support account-deletion; do
  grep -q '<h1>' "site/$page.html"
  aws s3api put-object --bucket "$bucket" --key "fe3dr.com/$page.html" --body "site/$page.html" --content-type 'text/html; charset=utf-8' --cache-control no-store --query VersionId
done
aws s3 cp site/assets/ "s3://$bucket/fe3dr.com/assets/" --recursive --cache-control public,max-age=31536000,immutable --only-show-errors --no-follow-symlinks
new=$(aws cloudfront update-function --name "$fn" --if-match "$etag" --function-config '{"Comment":"","Runtime":"cloudfront-js-2.0"}' --function-code fileb://infra/aws/sst/sites/viewer.js --query ETag --output text)
aws cloudfront publish-function --name "$fn" --if-match "$new" --query FunctionSummary.Status
aws s3api put-object --bucket "$bucket" --key fe3dr.com/index.html --body site/index.html --content-type text/html --cache-control no-store --query VersionId
aws cloudfront create-invalidation --distribution-id E2J6XN98F8OSNU --paths '/fe3dr.com/index.html' '/' '/index.html' --query Invalidation.Id
for page in privacy terms support account-deletion; do
  for suffix in '' /; do
    for attempt in {1..30}; do
      if curl -fsS "https://fe3dr.com/$page$suffix" | cmp -s - "site/$page.html"; then break; fi
      sleep 5
    done
    curl -fsS "https://fe3dr.com/$page$suffix" | cmp - "site/$page.html"
    echo "Verified /$page$suffix"
  done
done
