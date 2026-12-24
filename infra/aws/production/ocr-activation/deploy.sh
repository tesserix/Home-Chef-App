#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
cd infra/aws/production
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
digest=$(sed -n 's/^    api  *= "\(sha256:[0-9a-f]*\)"$/\1/p' runtime.tf)
[[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
old=arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:17
previous=sha256:5cd7c4fc1edec9efa729a94519c35235896b50bc1e87b895df1cb67edc324e36
[[ $digest != "$previous" ]]
tag=ocr-49cca746b9f3863a37bf9416dee78d5282deae0a-51677222747-1
[[ $(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text) == "$digest" ]]
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
[[ $(active) == "$old" ]]
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" --arg old "$repo@$previous" -f ocr-activation/task.jq > "$RUNNER_TEMP/task.json"
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
[[ $(active) == "$old" ]]
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
python3 check-origin.py
