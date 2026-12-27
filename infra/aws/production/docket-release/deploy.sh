#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $REVISION =~ ^[1-9][0-9]*$ && $PREVIOUS =~ ^sha256:[0-9a-f]{64}$ ]]
cluster=fe3dr-production
registry=838547582458.dkr.ecr.ap-south-1.amazonaws.com
repo=$registry/$cluster/api
old="arn:aws:ecs:ap-south-1:838547582458:task-definition/$cluster:$REVISION"
agent="$registry/$cluster/chef-agent@sha256:d7bc39b9881f2a81d9d2cd15a1e380f54ae43b74c1a4e9d435309657358fc6b9"
guard() {
  [[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
  aws ecs describe-services --cluster "$cluster" --services "$cluster" |
    jq -e --arg expected "$1" '.services[0] | .taskDefinition==$expected and .desiredCount>0 and .runningCount==.desiredCount and
      (.deployments|length)==1 and .deploymentConfiguration.minimumHealthyPercent==100 and .deploymentConfiguration.maximumPercent>=200'
}
guard "$old"
for component in api agent; do
  tag="docket-$component-$GITHUB_SHA-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
  docker tag "docket-$component" "$repo:$tag"
  docker push "$repo:$tag"
  digest=$(aws ecr describe-images --repository-name "$cluster/api" --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text)
  [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
  echo "$tag $digest" | tee -a "$GITHUB_STEP_SUMMARY"
  if [[ $component == api ]]; then api_image="$repo@$digest"; else agent_image="$repo@$digest"; fi
done
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --argjson revision "$REVISION" --arg previous "$repo@$PREVIOUS" --arg oldagent "$agent" \
    --arg api "$api_image" --arg agent "$agent_image" -f infra/aws/production/docket-release/task.jq > "$RUNNER_TEMP/task.json"
guard "$old"
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
guard "$old"
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
guard "$task"
curl -fsS --retry 3 --max-time 15 https://api.fe3dr.com/health/ready | jq -e '.ready == true'
bucket=s3://fe3dr-production-portals-838547582458/vendors.fe3dr.com
test -s "$RUNNER_TEMP/vendor/index.html"
[[ $(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' https://vendors.fe3dr.com/bff/api/v1/chef/onboarding/docket) == 401 ]]
aws s3 cp "$RUNNER_TEMP/vendor/" "$bucket/" --recursive --exclude index.html --only-show-errors
aws s3 cp "$RUNNER_TEMP/vendor/index.html" "$bucket/index.html" --content-type text/html --cache-control no-cache --only-show-errors
for n in {1..12}; do
  if curl -fsS --max-time 10 https://vendors.fe3dr.com/onboarding | cmp -s - "$RUNNER_TEMP/vendor/index.html"; then
    python3 infra/aws/production/check-web.py
    exit 0
  fi
  sleep 10
done
exit 1
