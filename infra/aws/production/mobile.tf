variable "federation_ready" {
  description = "Enable only when both Fe3dr provider registrations and their callback are verified."
  type        = bool
  default     = false
}

locals {
  providers = {
    ios          = ["Google", "SignInWithApple"]
    android      = ["Google"]
    admin-ios    = ["Google", "SignInWithApple"]
    delivery-ios = ["Google", "SignInWithApple"]
    vendor-ios   = ["Google", "SignInWithApple"]
  }
}

data "aws_ssm_parameter" "provider" {
  for_each        = var.federation_ready ? toset(["google/client-id", "google/client-secret", "apple/services-id", "apple/team-id", "apple/key-id", "apple/private-key"]) : toset([])
  name            = "/fe3dr/production/auth/${each.key}"
  with_decryption = true
}

resource "aws_cognito_identity_provider" "google" {
  count         = var.federation_ready ? 1 : 0
  user_pool_id  = aws_cognito_user_pool.users.id
  provider_name = "Google"
  provider_type = "Google"
  provider_details = {
    client_id        = data.aws_ssm_parameter.provider["google/client-id"].value
    client_secret    = data.aws_ssm_parameter.provider["google/client-secret"].value
    authorize_scopes = "openid email profile"
  }
  # Cognito adds its own discovery metadata after creation.
  lifecycle {
    ignore_changes = [
      provider_details["attributes_url_add_attributes"],
      provider_details["authorize_url"],
      provider_details["oidc_issuer"],
      provider_details["token_request_method"],
      provider_details["token_url"],
      provider_details["attributes_url"],
    ]
  }
  attribute_mapping = { email = "email", email_verified = "email_verified", name = "name", picture = "picture", username = "sub" }
}

resource "aws_cognito_identity_provider" "apple" {
  count         = var.federation_ready ? 1 : 0
  user_pool_id  = aws_cognito_user_pool.users.id
  provider_name = "SignInWithApple"
  provider_type = "SignInWithApple"
  provider_details = {
    client_id        = data.aws_ssm_parameter.provider["apple/services-id"].value
    team_id          = data.aws_ssm_parameter.provider["apple/team-id"].value
    key_id           = data.aws_ssm_parameter.provider["apple/key-id"].value
    private_key      = data.aws_ssm_parameter.provider["apple/private-key"].value
    authorize_scopes = "email name"
  }
  # Cognito adds its own discovery metadata after creation.
  # Apple never returns the private key. Manage rotation explicitly with the key ID.
  lifecycle {
    ignore_changes = [
      provider_details["attributes_url_add_attributes"],
      provider_details["authorize_url"],
      provider_details["oidc_issuer"],
      provider_details["token_request_method"],
      provider_details["token_url"],
      provider_details["private_key"],
    ]
  }
  attribute_mapping = { email = "email", email_verified = "email_verified", name = "name", username = "sub" }
}

resource "aws_cognito_user_pool_client" "mobile" {
  for_each                             = local.providers
  name                                 = "fe3dr-production-${each.key}"
  user_pool_id                         = aws_cognito_user_pool.users.id
  generate_secret                      = false
  explicit_auth_flows                  = ["ALLOW_REFRESH_TOKEN_AUTH"]
  allowed_oauth_flows_user_pool_client = var.federation_ready
  allowed_oauth_flows                  = var.federation_ready ? ["code"] : []
  allowed_oauth_scopes                 = var.federation_ready ? ["openid", "email", "profile"] : []
  supported_identity_providers         = var.federation_ready ? each.value : []
  callback_urls                        = ["homechef-${lookup({ admin-ios = "admin", vendor-ios = "vendor", delivery-ios = "delivery" }, each.key, "customer")}:/auth/callback"]
  prevent_user_existence_errors        = "ENABLED"
  enable_token_revocation              = true
  refresh_token_validity               = 30
  id_token_validity                    = 5
  access_token_validity                = 5
  token_validity_units {
    access_token  = "minutes"
    id_token      = "minutes"
    refresh_token = "days"
  }
  depends_on = [aws_cognito_identity_provider.google, aws_cognito_identity_provider.apple]
  lifecycle { prevent_destroy = true }
}

output "clients" { value = { for platform, client in aws_cognito_user_pool_client.mobile : platform => client.id } }
