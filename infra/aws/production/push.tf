# Only secret references enter state. The sender is needed for first import only.
variable "push_vault_key_arn" {
  description = "Secrets Manager reference to the base64-encoded 32-byte push vault key."
  type        = string
  default     = "arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/push-vault-87nH3u"
  validation {
    condition     = var.push_vault_key_arn == "" || can(regex("^arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/push-vault-[a-zA-Z0-9]{6}$", var.push_vault_key_arn))
    error_message = "Use the production Fe3dr push vault secret ARN."
  }
}

variable "fcm_sender_secret_arn" {
  description = "Optional one-time reference for importing the Firebase sender into PostgreSQL."
  type        = string
  default     = ""
  validation {
    condition     = var.fcm_sender_secret_arn == "" || (var.push_vault_key_arn != "" && can(regex("^arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/fcm-sender-[a-zA-Z0-9]{6}$", var.fcm_sender_secret_arn)))
    error_message = "An import requires the Fe3dr sender and an independent push vault key."
  }
}

locals {
  push_secrets = concat(
    var.push_vault_key_arn == "" ? [] : [{ name = "PUSH_VAULT_KEY", valueFrom = var.push_vault_key_arn }],
    var.fcm_sender_secret_arn == "" ? [] : [{ name = "FCM_SERVICE_ACCOUNT_JSON", valueFrom = var.fcm_sender_secret_arn }]
  )
}
