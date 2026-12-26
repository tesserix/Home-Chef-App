#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
fixture='{"family":"fe3dr-production","revision":23,"taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","containerDefinitions":[{"name":"api","image":"current","environment":[{"name":"FE3DR_PRIVATE_OCR","value":"enabled"}],"secrets":[{"name":"STRIPE_AU_TEST_SECRET_KEY","valueFrom":"arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-Example:stripe_au_test_secret_key::"}]},{"name":"portal","image":"unchanged"}]}'
wire() {
  jq -e --arg old current --arg image next --argjson enabled true -f task.jq
}
wire <<<"$fixture" | jq -e --argjson before "$fixture" '
  . == ($before | del(.revision) | .containerDefinitions[0].image="next")' >/dev/null
for change in '.revision=24' '.containerDefinitions[0].image="other"' \
  '.containerDefinitions[0].secrets=[]' '.containerDefinitions[0].secrets |= (. + .)' \
  '.containerDefinitions[0].secrets[0].valueFrom="other"'; do
  if jq "$change" <<<"$fixture" | wire >/dev/null; then exit 1; fi
done
