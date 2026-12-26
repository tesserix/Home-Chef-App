#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
fixture='{"family":"fe3dr-production","revision":25,"taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","containerDefinitions":[{"name":"api","image":"current","environment":[{"name":"FE3DR_PRIVATE_OCR","value":"enabled"}],"secrets":[{"name":"STRIPE_AU_TEST_SECRET_KEY","valueFrom":"arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-Example:stripe_au_test_secret_key::"}]},{"name":"auth-bff","image":"unchanged"}]}'
wire() {
  jq -e --arg old current --arg image next -f task.jq
}
wire <<<"$fixture" | jq -e --argjson before "$fixture" '
  (.containerDefinitions[0].secrets | length) == 6 and
  ([.containerDefinitions[0].secrets[].name] | sort) == ([
    "STRIPE_AU_TEST_SECRET_KEY", "STRIPE_NZ_TEST_SECRET_KEY",
    "STRIPE_AU_TEST_PUBLISHABLE_KEY", "STRIPE_NZ_TEST_PUBLISHABLE_KEY",
    "STRIPE_AU_TEST_CONNECT_WEBHOOK_SECRET", "STRIPE_NZ_TEST_CONNECT_WEBHOOK_SECRET"
  ] | sort) and
  (.containerDefinitions[0].secrets[5].valueFrom | endswith(":stripe_nz_test_connect_webhook_secret::")) and
  (.containerDefinitions[0].secrets |= .[:1]) == ($before | del(.revision) | .containerDefinitions[0].image="next" |
  .containerDefinitions[0].environment += [{"name":"STRIPE_AU_TEST_DIRECT_CHARGES","value":"true"},{"name":"STRIPE_NZ_TEST_DIRECT_CHARGES","value":"true"}])' >/dev/null
for change in '.revision=26' '.containerDefinitions[0].image="other"' \
  '.containerDefinitions[0].secrets=[]' '.containerDefinitions[0].secrets |= (. + .)' \
  '.containerDefinitions[0].environment += [{"name":"STRIPE_AU_LIVE_DIRECT_CHARGES","value":"true"}]' \
  '.containerDefinitions[0].secrets[0].valueFrom="other"'; do
  if jq "$change" <<<"$fixture" | wire >/dev/null; then exit 1; fi
done
