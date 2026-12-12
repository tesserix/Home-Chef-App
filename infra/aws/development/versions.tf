terraform {
  required_version = ">= 1.15, < 2.0"
  required_providers {
    aws        = { source = "hashicorp/aws", version = "~> 6.28" }
    archive    = { source = "hashicorp/archive", version = "~> 2.7" }
    cloudflare = { source = "cloudflare/cloudflare", version = "~> 5.0" }
  }
  backend "s3" {
    bucket              = "helivanta-development-tfstate-737498657979"
    key                 = "homechef/development/runtime.tfstate"
    region              = "ap-south-1"
    kms_key_id          = "arn:aws:kms:ap-south-1:737498657979:key/3860531c-6fda-4125-bebf-3b0f99582217"
    encrypt             = true
    use_lockfile        = true
    allowed_account_ids = ["737498657979"]
  }
}
provider "aws" {
  region              = "ap-south-1"
  allowed_account_ids = ["737498657979"]
  default_tags {
    tags = { product = "homechef", environment = "development", "managed-by" = "terraform", "cost-center" = "homechef" }
  }
}
provider "cloudflare" {}

variable "image_tag" {
  description = "Immutable application image tag (Git commit SHA). Bootstrap registers a stopped service until images and the database are ready."
  type        = string
  default     = "not-deployed"
}
variable "google_enabled" {
  description = "Enable only after the dedicated Google client has been stored and configured by scripts/configure-google.py."
  type        = bool
  default     = false
}
variable "google_version_id" {
  description = "Non-secret Secrets Manager version identifier, never a credential value."
  type        = string
  default     = "not-configured"
}
variable "start_service" {
  description = "First deployment only: requires Google and approved logical-database bootstrap to be complete. Scheduled scale-down is retained across later applies."
  type        = bool
  default     = false
  validation {
    condition     = !var.start_service || (var.google_enabled && var.image_tag != "not-deployed")
    error_message = "Starting the service requires configured Google authentication and a real image tag."
  }
}
locals {
  name          = "homechef-development"
  account       = "737498657979"
  region        = "ap-south-1"
  domain        = "dev.fe3dr.com"
  hosts         = [local.domain, "app.${local.domain}", "admin.${local.domain}", "vendors.${local.domain}", "delivery.${local.domain}", "api.${local.domain}"]
  private_cidrs = { "ap-south-1a" = "10.40.100.0/24", "ap-south-1c" = "10.40.101.0/24" }
  emails        = ["samyak.rout@gmail.com", "mahesh.sangawar@gmail.com"]
}

variable "cognito_client_ids" {
  description = "Existing public client IDs; pinned to separate app login from docs policy without a pool/trigger dependency cycle. Client postconditions verify these IDs."
  type        = object({ application = string, docs = string })
  validation {
    condition     = length(var.cognito_client_ids.application) > 0 && length(var.cognito_client_ids.docs) > 0 && var.cognito_client_ids.application != var.cognito_client_ids.docs
    error_message = "Application and docs require distinct existing Cognito client IDs."
  }
}

variable "stripe_credentials_ready" {
  description = "Inject Stripe slots after all eight stripe_* fields exist in the managed runtime secret."
  type        = bool
  default     = false
}

variable "stripe_markets_ready" {
  description = "Markets whose complete live/test Stripe credential fields exist in the runtime secret."
  type        = set(string)
  default     = []
  validation {
    condition     = alltrue([for country in var.stripe_markets_ready : contains(["AU", "NZ"], country)])
    error_message = "Stripe markets must be AU or NZ."
  }
}
