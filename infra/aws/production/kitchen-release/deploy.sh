#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
bucket=s3://fe3dr-production-portals-838547582458/vendors.fe3dr.com
previous=sha256:41548b835dac9775e3b605af2b490014406ffa990d1212d1d18d083a37da87ad
old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:19
folder=infra/aws/production/kitchen-release
digest=$(sed -n 's/^    api  *= "\(sha256:[0-9a-f]*\)"$/\1/p' infra/aws/production/runtime.tf)
tag=$(cat "$folder/image-tag")
[[ $tag =~ ^kitchen-([a-f0-9]{40})-[0-9]+-[0-9]+$ ]]
source_commit=${BASH_REMATCH[1]}
git fetch --no-tags --depth=1 origin "$source_commit"
git diff --exit-code "$source_commit" HEAD -- apps/api apps/vendor-portal packages infra/aws/Dockerfile.api "$folder/prepare.sh"
[[ $digest =~ ^sha256:[a-f0-9]{64}$ && $digest != "$previous" ]]
[[ $(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text) == "$digest" ]]
test -s "$RUNNER_TEMP/vendor/index.html"
grep -rqF '/chef/team' "$RUNNER_TEMP/vendor/assets"
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
[[ $(active) == "$old" ]]
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" --arg old "$repo@$previous" -f "$folder/task.jq" > "$RUNNER_TEMP/task.json"
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
[[ $(active) == "$old" ]]
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
python3 infra/aws/production/check-origin.py
for host in fe3dr.com vendors.fe3dr.com; do
  for route in team team/activity; do
    [[ $(curl --max-time 15 -sS -o /dev/null -w '%{http_code}' "https://$host/bff/api/v1/chef/$route") == 401 ]]
  done
done
aws s3 cp "$RUNNER_TEMP/vendor/" "$bucket/" --recursive --exclude index.html --only-show-errors
aws s3 cp "$RUNNER_TEMP/vendor/index.html" "$bucket/index.html" --content-type text/html --cache-control no-cache --only-show-errors
for n in {1..20}; do
  if curl -fsS --max-time 10 https://vendors.fe3dr.com/ | cmp -s - "$RUNNER_TEMP/vendor/index.html"; then
    python3 infra/aws/production/check-web.py
    exit 0
  fi
  sleep 10
done
exit 1
