terraform {
  required_version = ">= 1.11, < 2.0"
  required_providers {
    cloudflare = { source = "cloudflare/cloudflare", version = "= 5.30.0" }
    aws        = { source = "hashicorp/aws", version = "~> 6.28" }
  }
  backend "s3" {
    bucket              = "tesserix-tfstate-329930151578"
    key                 = "products/fe3dr/production/terraform.tfstate"
    region              = "ap-south-1"
    encrypt             = true
    use_lockfile        = true
    allowed_account_ids = ["329930151578"]
  }
}
provider "aws" {
  region              = "ap-south-1"
  allowed_account_ids = ["838547582458"]
  assume_role { role_arn = "arn:aws:iam::838547582458:role/OrganizationAccountAccessRole" }
  default_tags { tags = { product = "fe3dr", environment = "production", managed-by = "terraform" } }
}
