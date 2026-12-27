#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
fixture='{"family":"fe3dr-production","revision":34,"taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","containerDefinitions":[{"name":"api","image":"current","environment":[{"name":"FE3DR_PRIVATE_OCR","value":"enabled"},{"name":"STRIPE_AU_TEST_DIRECT_CHARGES","value":"true"},{"name":"STRIPE_NZ_TEST_DIRECT_CHARGES","value":"true"}],"secrets":[{"name":"STRIPE_AU_TEST_SECRET_KEY","valueFrom":"arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-Example:stripe_au_test_secret_key::"}]},{"name":"auth-bff","image":"unchanged"}]}'
fixture=$(jq '
  .containerDefinitions[0].environment += [{"name":"STRIPE_KITCHEN_COUNTRY","value":"AU"},{"name":"STRIPE_AU_PILOT_KITCHEN","value":"2bf166b6-9eff-4eca-aae5-e69f476f07f2"}]
  | .containerDefinitions[0].secrets += [
    {"name":"STRIPE_KITCHEN_ID","valueFrom":"kitchen_stripe_chef"},
    {"name":"STRIPE_KITCHEN_ACCOUNT","valueFrom":"kitchen_stripe_account"},
    {"name":"STRIPE_KITCHEN_SECRET","valueFrom":"kitchen_stripe_secret"},
    {"name":"STRIPE_KITCHEN_PUBLIC","valueFrom":"kitchen_stripe_public"},
    {"name":"STRIPE_KITCHEN_WEBHOOK","valueFrom":"kitchen_stripe_webhook"}
  ]
  | .containerDefinitions[0].secrets[1:] |= map(.valueFrom = ("arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-Example:" + .valueFrom + "::"))
  | .containerDefinitions[0].environment += [{"name":"STRIPE_OWNER_SETUP","value":"true"}]
  | .containerDefinitions[0].secrets += [{"name":"STRIPE_VAULT_KEY","valueFrom":"arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-Example:stripe_owner_vault_key::"}]
' <<<"$fixture")
wire() {
  jq -e --arg old current --arg image next -f task.jq
}
wire <<<"$fixture" | jq -e --argjson before "$fixture" '
  . == ($before | del(.revision) | .containerDefinitions[0].image="next")' >/dev/null
for change in '.containerDefinitions[0].secrets += [{"name":"STRIPE_VAULT_KEY","valueFrom":"other"}]' \
  '.containerDefinitions[0].environment += [{"name":"STRIPE_OWNER_SETUP","value":"false"}]' \
  '.containerDefinitions[0].secrets[-1].valueFrom="wrong"' \
  '.containerDefinitions[0].environment[-1].value="false"' \
  '.containerDefinitions[0].secrets[1].valueFrom="other"' \
  '.containerDefinitions[0].environment += [{"name":"STRIPE_AU_PILOT_KITCHEN","value":"other"}]' \
  '.containerDefinitions[0].environment += [{"name":"STRIPE_KITCHEN_COUNTRY","value":"NZ"}]' '.revision=28' '.containerDefinitions[0].image="other"' \
  '.containerDefinitions[0].secrets=[]' '.containerDefinitions[0].secrets |= (. + .)' \
  '.containerDefinitions[0].environment += [{"name":"STRIPE_AU_LIVE_DIRECT_CHARGES","value":"true"}]' \
  '.containerDefinitions[0].environment[1].value="false"' \
  '.containerDefinitions[0].secrets[0].valueFrom="other"'; do
  if jq "$change" <<<"$fixture" | wire >/dev/null; then exit 1; fi
done
