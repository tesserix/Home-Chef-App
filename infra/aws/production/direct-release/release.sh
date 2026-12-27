#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:30
previous=sha256:80dd8189d30b3764d322009940228b0c54cbff09ee1a8b8459aa2c1755b97d36
folder=infra/aws/production/direct-release
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
guard() {
  [[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" && $(active) == "$old" ]]
}
guard
if [[ $1 == publish ]]; then
  tag=direct-$GITHUB_SHA-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT
  docker buildx build --platform linux/arm64 --provenance=false --file infra/aws/Dockerfile.api --tag "$repo:$tag" --load .
  docker push "$repo:$tag"
  digest=$(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text)
  [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
  echo "$tag $digest" | tee -a "$GITHUB_STEP_SUMMARY"
  exit 0
fi
[[ $1 == activate ]]
tag=$(cat "$folder/image-tag")
[[ $tag =~ ^direct-([a-f0-9]{40})-[0-9]+-[0-9]+$ ]]
source_commit=${BASH_REMATCH[1]}
git fetch --no-tags --depth=1 origin "$source_commit"
git diff --exit-code "$source_commit" HEAD -- apps/api apps/vendor-portal apps/web packages infra/aws/Dockerfile.api pnpm-lock.yaml
digest=$(sed -n 's/^    api  *= "\(sha256:[0-9a-f]*\)"$/\1/p' infra/aws/production/runtime.tf)
[[ $digest =~ ^sha256:[a-f0-9]{64}$ && $digest != "$previous" ]]
[[ $(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text) == "$digest" ]]
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" --arg old "$repo@$previous" -f "$folder/task.jq" > "$RUNNER_TEMP/task.json"
guard
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
guard
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
python3 infra/aws/production/check-web.py
