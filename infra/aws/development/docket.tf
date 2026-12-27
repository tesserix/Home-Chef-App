variable "onboarding_agent_digest" {
  description = "Verified development agent digest. Leave blank until the schema and development gateway identity are ready."
  type        = string
  default     = ""
  validation {
    condition     = var.onboarding_agent_digest == "" || can(regex("^sha256:[a-f0-9]{64}$", var.onboarding_agent_digest))
    error_message = "Pin the immutable development agent image digest."
  }
}

module "vendor_onboarding" {
  source       = "../modules/vendor-onboarding"
  count        = local.onboarding_enabled || var.docket_schema_api_digest != "" ? 1 : 0
  name         = local.name
  account      = local.account
  runtime_role = aws_iam_role.runtime.id
}

locals {
  onboarding_enabled = var.onboarding_agent_digest != ""
  onboarding_environment = local.onboarding_enabled ? merge(module.vendor_onboarding[0].environment, {
    CHEF_AGENT_URL = "http://127.0.0.1:8082"
  }) : {}
  onboarding_secrets = local.onboarding_enabled ? { chef_agent_token = "CHEF_AGENT_TOKEN" } : {}
  onboarding_containers = local.onboarding_enabled ? [{
    name              = "chef-agent"
    entryPoint        = ["/opt/adk-venv/bin/uvicorn"]
    command           = ["chef_agent.main:create_app", "--app-dir", "src", "--factory", "--host", "127.0.0.1", "--port", "8082", "--no-access-log"]
    image             = "${aws_ecr_repository.application["api"].repository_url}@${var.onboarding_agent_digest}"
    memoryReservation = 256
    memory            = 512
    essential         = false
    restartPolicy     = { enabled = true, restartAttemptPeriod = 60 }
    logConfiguration  = local.log_configuration
    environment = [
      { name = "FE3DR_GATEWAY_URL", value = "https://agentgateway.tesserix.app/v1" },
      { name = "FE3DR_GATEWAY_MODEL", value = "vertex-chat" }
    ]
    secrets = [for field, env in merge(local.onboarding_secrets, {
      fe3dr_client_id = "FE3DR_CLIENT_ID", fe3dr_client_secret = "FE3DR_CLIENT_SECRET"
    }) : { name = env, valueFrom = "${aws_secretsmanager_secret.runtime.arn}:${field}::" }]
  }] : []
}
