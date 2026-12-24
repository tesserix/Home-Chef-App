#!/usr/bin/env bash
# Image publication only. Terraform owns the function, its permissions and
# the task definition. Never activate upload enforcement ahead of the worker.
set -euo pipefail
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $AWS_REGION == ap-south-1 && $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
active=$(aws ecs describe-services --cluster fe3dr-production --services fe3dr-production --query 'services[0].taskDefinition' --output text)
[[ $active == arn:aws:ecs:ap-south-1:838547582458:task-definition/fe3dr-production:18 ]]
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
tag=retention-$GITHUB_SHA-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT
docker buildx build --platform linux/arm64 --provenance=false --file infra/aws/Dockerfile.api --tag "$repo:$tag" --load .
docker image inspect "$repo:$tag" --format "{{.Id}}"
docker push "$repo:$tag"
digest=$(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text)
[[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
echo "Fe3dr retention API image: $repo@$digest" | tee -a "$GITHUB_STEP_SUMMARY"
