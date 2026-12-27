#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
sample='{"family":"fe3dr-production","revision":32,"executionRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-execution","taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","containerDefinitions":[{"name":"api","image":"previous","secrets":[{"name":"DB_PASSWORD","valueFrom":"existing"}],"environment":[]},{"name":"auth","image":"unchanged"}]}'
transform() {
  jq -e --arg image next --arg old previous --arg phase "$1" -f task.jq
}
bootstrap=$(transform bootstrap <<< "$sample")
jq -e '.containerDefinitions[0].environment == [{"name":"PUSH_VALIDATE_SENDER","value":"true"}]' <<< "$bootstrap"
transform steady <<< "$sample" | jq -e '.containerDefinitions[0].environment == []'
jq -e '.containerDefinitions[0].secrets|map(.name)==["DB_PASSWORD","PUSH_VAULT_KEY","FCM_SERVICE_ACCOUNT_JSON"]' <<< "$bootstrap"
transform steady <<< "$sample" | jq -e '.containerDefinitions[1].image=="unchanged" and (.containerDefinitions[0].secrets|map(.name)==["DB_PASSWORD","PUSH_VAULT_KEY"])'
if jq '.revision=33' <<< "$sample" | transform bootstrap; then exit 1; fi
