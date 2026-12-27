#!/usr/bin/env bash
set -euo pipefail
[[ $RUNNER_ENVIRONMENT == github-hosted && $GITHUB_REF == refs/heads/main && $AWS_REGION == ap-south-1 ]]
[[ $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
tag=push-smoke-$GITHUB_RUN_ID
service=$(aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0]')
base=$(jq -er '.taskDefinition' <<<"$service")
network=$(jq -ec '.networkConfiguration | select(.awsvpcConfiguration.assignPublicIp=="DISABLED")' <<<"$service")
aws ecr get-login-password | docker login --username AWS --password-stdin "${repo%%/*}"
docker push "$repo:$tag"
digest=$(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text)
[[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]

# Only borrow the API's database and push configuration. No application task
# role, sidecars, listeners, service update or startup migration.
aws ecs describe-task-definition --task-definition "$base" --query taskDefinition |
  jq -e --arg image "$repo@$digest" -f infra/aws/push-smoke/task.jq > "$RUNNER_TEMP/smoke.json"
definition=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/smoke.json" --query taskDefinition.taskDefinitionArn --output text)
task=$(aws ecs run-task --cluster "$cluster" --launch-type FARGATE --task-definition "$definition" \
  --network-configuration "$network" --client-token "push-smoke-$GITHUB_RUN_ID" --count 1 |
  jq -er 'select(.failures == [] and (.tasks|length)==1) | .tasks[0].taskArn')
aws ecs wait tasks-stopped --cluster "$cluster" --tasks "$task"
code=$(aws ecs describe-tasks --cluster "$cluster" --tasks "$task" |
  jq -er '.tasks[0] | select(.stopCode=="EssentialContainerExited") | .containers[] | select(.name=="push-smoke") | .exitCode')
[[ $code =~ ^(0|2|3|[23][023])$ ]] || { echo "Push task did not complete"; exit 1; }
status=("FCM accepted" "" "No active registration" "Send failed")
printf 'Customer — %s\n\nVendor — %s\n' "${status[code/10]}" "${status[code%10]}" | tee -a "$GITHUB_STEP_SUMMARY"
[[ $code == 0 ]]
