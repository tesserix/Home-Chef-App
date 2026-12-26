# Reference an existing sandbox secret by ARN. Never load its value into state.
variable "stripe_au_test_secret_arn" {
  type    = string
  default = ""
  validation {
    condition     = var.stripe_au_test_secret_arn == "" || can(regex("^arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/stripe-au-test-[a-zA-Z0-9]{6}$", var.stripe_au_test_secret_arn))
    error_message = "Use the Fe3dr AU sandbox secret from the production API account."
  }
}

locals {
  stripe_test_bindings = var.stripe_au_test_secret_arn == "" ? [] : [
    for field in ["secret_key", "publishable_key", "webhook_secret"] : {
      name      = "STRIPE_AU_TEST_${upper(field)}"
      valueFrom = "${var.stripe_au_test_secret_arn}:${field}::"
    }
  ]
}

# Stripe does not send a browser session. The API verifies the raw signed body.
resource "aws_lb_listener_rule" "stripe_webhook" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 26
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["api"].arn
  }
  condition {
    host_header { values = ["api.fe3dr.com"] }
  }
  condition {
    path_pattern { values = ["/api/webhooks/stripe"] }
  }
  condition {
    http_request_method { values = ["POST"] }
  }
}

variable "stripe_vault_key_arn" {
  type    = string
  default = ""
  validation {
    condition     = var.stripe_vault_key_arn == "" || can(regex("^arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/stripe-vault-[a-zA-Z0-9]{6}$", var.stripe_vault_key_arn))
    error_message = "Use the dedicated Fe3dr Stripe vault secret."
  }
}

locals {
  stripe_vault_binding = var.stripe_vault_key_arn == "" ? [] : [{
    name      = "STRIPE_VAULT_KEY"
    valueFrom = var.stripe_vault_key_arn
  }]
}
