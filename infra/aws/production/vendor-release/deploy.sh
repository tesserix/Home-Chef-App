#!/usr/bin/env bash
set -euo pipefail
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted && $REVISION == 17 ]]
[[ $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $AWS_REGION == ap-south-1 && $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
bucket=s3://fe3dr-production-portals-838547582458/vendors.fe3dr.com
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
old="arn:aws:ecs:ap-south-1:838547582458:task-definition/$cluster:$REVISION"
[[ $(active) == "$old" ]]
test -s "$RUNNER_TEMP/vendor/index.html"
tag=vendor-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}
docker buildx build --platform linux/arm64 --provenance=false --file infra/aws/Dockerfile.api --tag "$repo:$tag" --push .
digest=$(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text)
[[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
echo "API digest $digest"
umask 077
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" '
    select(.family=="fe3dr-production" and ([.containerDefinitions[] | select(.name=="api")] | length)==1)
    | del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
    | (.containerDefinitions[] | select(.name=="api").image) = $image
  ' > "$RUNNER_TEMP/task.json"
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
[[ $(active) == "$old" ]]
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
aws s3 cp "$RUNNER_TEMP/vendor/" "$bucket/" --recursive --exclude index.html --only-show-errors
aws s3 cp "$RUNNER_TEMP/vendor/index.html" "$bucket/index.html" --content-type text/html --cache-control no-cache --only-show-errors
for n in {1..12}; do
  if curl -fsS --max-time 10 https://vendors.fe3dr.com/ | cmp -s - "$RUNNER_TEMP/vendor/index.html"; then
    python3 infra/aws/production/check-web.py
    for route in assist remind; do
      [[ $(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' -X POST "https://vendors.fe3dr.com/bff/api/v1/chef/onboarding/$route") == 401 ]]
    done
    exit 0
  fi
  sleep 10
done
exit 1
