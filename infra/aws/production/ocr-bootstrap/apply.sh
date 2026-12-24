#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $GITHUB_REF == refs/heads/main && $RUNNER_ENVIRONMENT == github-hosted ]]
[[ $(aws sts get-caller-identity --query Account --output text) == 838547582458 ]]
cd "$RUNNER_TEMP/ocr"
terraform plan -no-color -input=false -out=worker.tfplan
terraform show -json worker.tfplan | jq -e '
  [.resource_changes[] | select(.change.actions != ["no-op"])] as $changes |
  ($changes | all(.change.actions == ["create"])) and
  ([$changes[].address] | sort == ["aws_cloudwatch_log_group.ocr","aws_iam_role.ocr","aws_iam_role_policy.invoke_ocr","aws_iam_role_policy.ocr","aws_lambda_function.ocr"])'
terraform apply -input=false -no-color worker.tfplan
