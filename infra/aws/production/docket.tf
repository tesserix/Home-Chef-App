variable "assisted_onboarding" {
  description = "Enable only after the approved database migration and compatible API and chef-agent release."
  type        = bool
  default     = false
}

module "vendor_onboarding" {
  source       = "../modules/vendor-onboarding"
  count        = var.assisted_onboarding || var.provision_docket ? 1 : 0
  name         = local.name
  account      = local.account
  runtime_role = aws_iam_role.runtime.id
}

locals {
  docket_environment = var.assisted_onboarding ? module.vendor_onboarding[0].environment : {}
}

variable "provision_docket" {
  description = "Keep delivery infrastructure independent of vendor access."
  type        = bool
  default     = false
}
