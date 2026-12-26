#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
previous=sha256:6b18e523ea0345f022918480aac270009482eb9708744ca84a9b810173e225ed
old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:24
folder=infra/aws/production/web-auth-release
digest=$(sed -n 's/^    auth-bff  *= "\(sha256:[0-9a-f]*\)"$/\1/p' infra/aws/production/runtime.tf)
tag=$(cat "$folder/image-tag")
[[ $tag =~ ^auth-bff-([a-f0-9]{40})-[0-9]+-[0-9]+$ ]]
source_commit=${BASH_REMATCH[1]}
git fetch --no-tags --depth=1 origin "$source_commit"
git diff --exit-code "$source_commit" HEAD -- apps/auth-bff infra/aws/Dockerfile.auth-bff infra/aws/auth-bff-entrypoint.sh
[[ $digest =~ ^sha256:[a-f0-9]{64}$ && $digest != "$previous" ]]
[[ $(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text) == "$digest" ]]
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
[[ $(active) == "$old" ]]
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" --arg old "${repo%/api}/auth-bff@$previous" -f "$folder/task.jq" > "$RUNNER_TEMP/task.json"
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
[[ $(active) == "$old" ]]
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
python3 "$folder/verify.py"
