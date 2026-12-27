#!/usr/bin/env bash
set -euo pipefail
cd infra/aws/production/docket-release
fixture='{"family":"fe3dr-production","revision":38,"taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","executionRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-execution","containerDefinitions":[{"name":"api","image":"previous","environment":[]},{"name":"auth-bff","image":"unchanged"},{"name":"chef-agent","image":"agent"}]}'
render() {
  jq -e --argjson revision 38 --arg previous previous --arg oldagent agent --arg api new --arg agent updated -f task.jq
}
render <<< "$fixture" | jq -e '
  .containerDefinitions[0].environment[0].value=="20261227000001" and (.containerDefinitions[0].environment[1].value|endswith("-start")) and (.containerDefinitions[0].environment[2].value|endswith("-work")) and
  .containerDefinitions[0].dependsOn[0].condition=="HEALTHY" and
  .containerDefinitions[1].image=="unchanged" and .containerDefinitions[2].image=="updated" and
  .containerDefinitions[2].healthCheck.command[0]=="CMD" and (has("revision")|not)'
for bad in '.revision=39' '.containerDefinitions[0].image="other"' '.containerDefinitions[2].image="other"' '.containerDefinitions[0].environment=[{name:"DOCKET_START_QUEUE"}]'; do
  if jq "$bad" <<< "$fixture" | render; then exit 1; fi
done
