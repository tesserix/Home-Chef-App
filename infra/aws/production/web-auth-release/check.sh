#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
fixture='{"family":"fe3dr-production","revision":24,"taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","containerDefinitions":[{"name":"api","image":"same"},{"name":"auth-bff","image":"current","secrets":[{"name":"example","valueFrom":"unchanged"}]}]}'
transform() {
  jq -e --arg old current --arg image next -f task.jq
}
transform <<<"$fixture" | jq -e --argjson before "$fixture" '
  . == ($before | del(.revision) | .containerDefinitions[1].image="next")' >/dev/null
for change in '.revision=25' '.containerDefinitions[1].image="other"' \
  '.containerDefinitions[1].name="other"' '.containerDefinitions |= (. + .)'; do
  if jq "$change" <<<"$fixture" | transform >/dev/null; then exit 1; fi
done
