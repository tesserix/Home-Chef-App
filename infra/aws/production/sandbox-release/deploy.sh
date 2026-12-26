#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
previous=sha256:a92fc05fa7706a8918a5b03b847f28ba4ba328b15d5890036ae861191fa88002
old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:21
folder=infra/aws/production/sandbox-release
digest=$(sed -n 's/^    api  *= "\(sha256:[0-9a-f]*\)"$/\1/p' infra/aws/production/runtime.tf)
tag=$(cat "$folder/image-tag")
[[ $tag =~ ^sandbox-([a-f0-9]{40})-[0-9]+-[0-9]+$ ]]
source_commit=${BASH_REMATCH[1]}
git fetch --no-tags --depth=1 origin "$source_commit"
git diff --exit-code "$source_commit" HEAD -- apps/api apps/vendor-portal packages infra/aws/Dockerfile.api "$folder/prepare.sh"
[[ $digest =~ ^sha256:[a-f0-9]{64}$ && $digest != "$previous" ]]
[[ $(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text) == "$digest" ]]
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
enabled=$(sed -n 's/^  stripe_au_sandbox *= \(true\|false\)$/\1/p' infra/aws/production/runtime.tf)
[[ $enabled == true || $enabled == false ]]
if [[ $enabled == true ]]; then
  # Attach only a provisioned secret reference to the existing sandbox image.
  [[ $digest == sha256:4128be5ca9d62d1d0a7d90046b190b08b5400c997c667e62699ee8c49215402a ]]
  previous=$digest
  old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:22
fi
[[ $(active) == "$old" ]]
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --argjson enabled "$enabled" --arg image "$repo@$digest" --arg old "$repo@$previous" -f "$folder/task.jq" > "$RUNNER_TEMP/task.json"
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
[[ $(active) == "$old" ]]
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
python3 infra/aws/production/check-origin.py
