#!/usr/bin/env bash
# Reuse the production definitions without granting this job access to the
# shared backend, database or provider secrets. The parent stack imports the
# five stable IDs on its next reconciliation.
set -euo pipefail
[[ $RUNNER_ENVIRONMENT == github-hosted ]]
cd infra/aws/production
dir=$RUNNER_TEMP/ocr
mkdir -m 700 "$dir"
sed 's/aws_iam_role.runtime.id/"fe3dr-production-runtime"/' ocr.tf > "$dir/ocr.tf"
jq '{ocr_image}' production.auto.tfvars.json > "$dir/ocr.auto.tfvars.json"
cp .terraform.lock.hcl "$dir/"
cd "$dir"
cat > versions.tf <<'TF'
terraform {
  required_providers {
    aws = { source = "hashicorp/aws", version = "= 6.75.0" }
  }
}
provider "aws" {
  region              = "ap-south-1"
  allowed_account_ids = ["838547582458"]
  default_tags { tags = { product = "fe3dr", environment = "production", managed-by = "terraform" } }
}
TF
terraform init -input=false -no-color -lockfile=readonly
terraform validate
