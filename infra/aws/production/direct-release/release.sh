#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:25
previous=sha256:aa2f67b2933c36a52de5b8f5ce0b7fd90bcd490a8ef999cc2c3e73b83c97f542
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
for app in web vendor-portal; do test -s "$RUNNER_TEMP/$app/index.html"; done
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" --arg old "$repo@$previous" -f "$folder/task.jq" > "$RUNNER_TEMP/task.json"
guard
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
guard
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
publish_site() {
  local src="$RUNNER_TEMP/$1" dst="s3://fe3dr-production-portals-838547582458/$2"
  aws s3 cp "$src/" "$dst/" --recursive --exclude index.html --only-show-errors
  aws s3 cp "$src/index.html" "$dst/index.html" --content-type text/html --cache-control no-cache --only-show-errors
}
publish_site vendor-portal vendors.fe3dr.com
publish_site web fe3dr.com
for n in {1..12}; do
  if curl -fsS --max-time 10 https://vendors.fe3dr.com/dashboard | cmp -s - "$RUNNER_TEMP/vendor-portal/index.html" &&
     curl -fsS --max-time 10 https://fe3dr.com/chefs | cmp -s - "$RUNNER_TEMP/web/index.html"; then
    python3 infra/aws/production/check-web.py
    exit 0
  fi
  sleep 10
done
exit 1
