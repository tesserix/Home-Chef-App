#!/usr/bin/env bash
set -euo pipefail
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
[[ $AWS_REGION == ap-south-1 && $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
umask 077
REVISION=39
previous=sha256:d3800bc34c58deaf44fa46ecf2212f9b9bb0eab73b258b7ae0198594b594016e
cluster=fe3dr-production
repo=838547582458.dkr.ecr.ap-south-1.amazonaws.com/fe3dr-production/api
bucket=s3://fe3dr-production-portals-838547582458/vendors.fe3dr.com
active() {
  aws ecs describe-services --cluster "$cluster" --services "$cluster" --query 'services[0].taskDefinition' --output text
}
old="arn:aws:ecs:ap-south-1:838547582458:task-definition/$cluster:$REVISION"
[[ $(active) == "$old" ]]
test -s "$RUNNER_TEMP/vendor/index.html"
tag=referrals-${GITHUB_SHA}-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}
docker buildx build --platform linux/arm64 --provenance=false --file infra/aws/Dockerfile.api --tag "$repo:$tag" --load .
docker push "$repo:$tag"
digest=$(aws ecr describe-images --repository-name fe3dr-production/api --image-ids imageTag="$tag" --query 'imageDetails[0].imageDigest' --output text)
[[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
echo "$tag $digest" | tee -a "$GITHUB_STEP_SUMMARY"
aws ecs describe-task-definition --task-definition "$old" --query taskDefinition |
  jq -e --arg image "$repo@$digest" --arg previous "$repo@$previous" '
    select(.family=="fe3dr-production" and .revision==39 and [.containerDefinitions[] | select(.name=="api").image]==[$previous] and ([.containerDefinitions[] | select(.name=="api")] | length)==1)
    | del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
    | (.containerDefinitions[] | select(.name=="api").image) = $image
  ' > "$RUNNER_TEMP/task.json"
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
task=$(aws ecs register-task-definition --cli-input-json "file://$RUNNER_TEMP/task.json" --query taskDefinition.taskDefinitionArn --output text)
[[ $(active) == "$old" ]]
aws ecs update-service --cluster "$cluster" --service "$cluster" --task-definition "$task" --query service.taskDefinition
aws ecs wait services-stable --cluster "$cluster" --services "$cluster"
[[ $(active) == "$task" ]]
curl --retry 3 -fsS --max-time 15 https://api.fe3dr.com/health/ready | jq -e '.ready == true'
[[ $(git ls-remote origin refs/heads/main | cut -f1) == "$GITHUB_SHA" ]]
curl -fsS --max-time 15 https://api.fe3dr.com/api/v1/locations/countries |
  jq -e '(.data | map({key:.code,value:.currencyCode}) | from_entries) | .AU=="AUD" and .NZ=="NZD" and .IN=="INR"'
aws s3 cp "$RUNNER_TEMP/vendor/" "$bucket/" --recursive --exclude index.html --only-show-errors
aws s3 cp "$RUNNER_TEMP/vendor/index.html" "$bucket/index.html" --content-type text/html --cache-control no-cache --only-show-errors
for n in {1..12}; do
  if curl -fsS --max-time 10 https://vendors.fe3dr.com/rewards | cmp -s - "$RUNNER_TEMP/vendor/index.html"; then
    python3 infra/aws/production/check-web.py
    [[ $(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' https://vendors.fe3dr.com/bff/api/v1/chef/rewards) == 401 ]]
    exit 0
  fi
  sleep 10
done
exit 1
