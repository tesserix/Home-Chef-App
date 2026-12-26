#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
runtime=arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-Example
fixture=$(jq -n --arg runtime "$runtime" '{
  family:"fe3dr-production",revision:22,
  taskRoleArn:"arn:aws:iam::838547582458:role/fe3dr-production-runtime",
  containerDefinitions:[
    {name:"api",image:"current",environment:[{name:"FE3DR_PRIVATE_OCR",value:"enabled"}],
      secrets:[{name:"DB_PASSWORD",valueFrom:($runtime+":db_password::")}]},
    {name:"portal",image:"unchanged"}
  ]
}')
wire() {
  jq -e --arg old current --arg image current --argjson enabled true -f task.jq
}
result=$(wire <<<"$fixture")
jq -e --argjson before "$fixture" --arg runtime "$runtime" '
  . == ($before | del(.revision) | .containerDefinitions[0].secrets += [
    {name:"STRIPE_AU_TEST_SECRET_KEY",valueFrom:($runtime+":stripe_au_test_secret_key::")}
  ])' <<<"$result" >/dev/null
for change in '.revision=23' '.containerDefinitions[0].image="other"' \
  '.containerDefinitions[0].secrets=[]' \
  '.containerDefinitions[0].secrets += [{name:"STRIPE_AU_TEST_SECRET_KEY"}]' \
  '.containerDefinitions[0].secrets[0].valueFrom="other:db_password::"'; do
  if jq "$change" <<<"$fixture" | wire >/dev/null; then exit 1; fi
done
