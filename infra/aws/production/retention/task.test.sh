#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
task='{"family":"fe3dr-production","revision":18,"taskRoleArn":"arn:aws:iam::838547582458:role/fe3dr-production-runtime","containerDefinitions":[{"name":"api","image":"old","environment":[{"name":"PORT","value":"8000"},{"name":"FE3DR_PRIVATE_OCR","value":"enabled"}]},{"name":"auth-bff","image":"same"}]}'
render() { jq -e --arg image new --arg old old -f task.jq; }
render <<< "$task" | jq -e '
  .containerDefinitions == [
    {"name":"api","image":"new","environment":[{"name":"PORT","value":"8000"},{"name":"FE3DR_PRIVATE_OCR","value":"enabled"}]},
    {"name":"auth-bff","image":"same"}] and (has("revision")|not)'
for change in '.revision=19' '.containerDefinitions[0].environment=[]' '.containerDefinitions[0].environment[1].value="disabled"' '.family="different"' '.taskRoleArn="other"' '.containerDefinitions[0].image="changed"' '.containerDefinitions=[]'; do
  if jq "$change" <<< "$task" | render >/dev/null; then exit 1; fi
done
