#!/usr/bin/env bash
# Verify the signed-out response without running JavaScript or relying on
# byte equality after intermediary HTML formatting.
set -euo pipefail
[[ $RUNNER_ENVIRONMENT == github-hosted ]]
dir=$(mktemp -d)
check_page() {
  local html=$1 slug=$2
  grep -Fq '<h1>' "$html" && grep -Fq 'href="/account-deletion"' "$html" &&
  grep -Fq 'href="mailto:support@fe3dr.com' "$html" &&
  ! grep -Eiq 'DRAFT|not yet in force|cdn-cgi/l/email-protection|__cf_email__' "$html" || return 1
  case "$slug" in
    privacy) grep -Fq 'PostHog' "$html" && grep -Fq '90 days' "$html" && grep -Fq 'Fe3dr Admin' "$html" ;;
    terms) grep -Fq 'Terms of Service' "$html" ;;
    support) grep -Fq 'Fe3dr support' "$html" ;;
    account-deletion) grep -Fq '90 days' "$html" && grep -Fq 'mailto:support@fe3dr.com?subject=Delete' "$html" && grep -Fq 'mailto:support@fe3dr.com?subject=Remove' "$html" ;;
  esac
}
for page in privacy terms support account-deletion; do
  if [[ -n ${1:-} ]]; then
    check_page "$1/$page.html" "$page" || exit 1
    continue
  fi
  for suffix in '' /; do
    for attempt in {1..12}; do
      if curl -fsS --max-time 12 "https://fe3dr.com/$page$suffix" -o "$dir/body" && check_page "$dir/body" "$page"; then
        echo "Verified /$page$suffix"
        break
      fi
      if [[ $attempt == 12 ]]; then echo "::error::Unable to verify /$page$suffix"; exit 1; fi
      sleep 5
    done
  done
done
