data "archive_file" "access" {
  type        = "zip"
  source_file = "${path.module}/../functions/access.mjs"
  output_path = "${path.module}/.access.zip"
}
resource "aws_cloudwatch_log_group" "access" {
  name              = "/aws/lambda/${local.name}-access"
  retention_in_days = 7
}
resource "aws_iam_role" "access" {
  name               = "${local.name}-access"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Principal = { Service = "lambda.amazonaws.com" }, Action = "sts:AssumeRole" }] })
}
resource "aws_iam_role_policy" "access_logs" {
  role   = aws_iam_role.access.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = "${aws_cloudwatch_log_group.access.arn}:*" }] })
}
resource "aws_lambda_function" "access" {
  function_name                  = "${local.name}-access"
  role                           = aws_iam_role.access.arn
  runtime                        = "nodejs24.x"
  architectures                  = ["arm64"]
  handler                        = "access.handler"
  filename                       = data.archive_file.access.output_path
  source_code_hash               = data.archive_file.access.output_base64sha256
  timeout                        = 5
  memory_size                    = 128
  reserved_concurrent_executions = 5
  environment {
    variables = {
      APPLICATION_CLIENT_ID = var.cognito_client_ids.application
      DOCS_CLIENT_ID        = var.cognito_client_ids.docs
    }
  }
  depends_on = [aws_iam_role_policy.access_logs]
}
resource "aws_cognito_user_pool" "access" {
  name                     = "${local.name}-access"
  deletion_protection      = "ACTIVE"
  username_attributes      = ["email"]
  auto_verified_attributes = ["email"]
  admin_create_user_config { allow_admin_create_user_only = true }
  lambda_config {
    pre_sign_up = aws_lambda_function.access.arn
    pre_token_generation_config {
      lambda_arn     = aws_lambda_function.access.arn
      lambda_version = "V2_0"
    }
  }
  user_pool_tier = "ESSENTIALS"
  lifecycle { prevent_destroy = true }
}
resource "aws_lambda_permission" "cognito" {
  statement_id   = "CognitoDevelopmentAccess"
  action         = "lambda:InvokeFunction"
  function_name  = aws_lambda_function.access.function_name
  principal      = "cognito-idp.amazonaws.com"
  source_account = local.account
  source_arn     = aws_cognito_user_pool.access.arn
}
resource "aws_cognito_user_pool_domain" "access" {
  domain       = "homechef-development-${local.account}"
  user_pool_id = aws_cognito_user_pool.access.id
}
resource "aws_secretsmanager_secret" "google" {
  name                    = "/homechef/development/google-oauth"
  description             = "Dedicated Google client for the HomeChef development access gate; value managed outside Terraform"
  recovery_window_in_days = 30
  lifecycle { prevent_destroy = true }
}
# Provider creation is performed by a repository-owned script so the Google
# credential value is never read into a Terraform plan or state.
resource "terraform_data" "google" {
  count            = var.google_enabled ? 1 : 0
  triggers_replace = [var.google_version_id, filesha256("${path.module}/../scripts/configure-google.py")]
  provisioner "local-exec" {
    command = "python3 ${path.module}/../scripts/configure-google.py --pool ${aws_cognito_user_pool.access.id} --secret ${aws_secretsmanager_secret.google.arn} --version ${var.google_version_id}"
  }
  depends_on = [aws_lambda_permission.cognito]
}
resource "aws_cognito_user_pool_client" "edge" {
  name                                 = "${local.name}-load-balancer"
  user_pool_id                         = aws_cognito_user_pool.access.id
  generate_secret                      = true
  allowed_oauth_flows_user_pool_client = true
  allowed_oauth_flows                  = ["code"]
  allowed_oauth_scopes                 = ["openid", "email", "profile"]
  supported_identity_providers         = var.google_enabled ? ["Google"] : []
  callback_urls                        = ["https://api.${local.domain}/oauth2/idpresponse"]
  logout_urls                          = ["https://${local.domain}/"]
  prevent_user_existence_errors        = "ENABLED"
  enable_token_revocation              = true
  explicit_auth_flows                  = []
  access_token_validity                = 5
  id_token_validity                    = 5
  refresh_token_validity               = 1
  token_validity_units {
    access_token  = "minutes"
    id_token      = "minutes"
    refresh_token = "days"
  }
  lifecycle {
    postcondition {
      condition     = self.id == var.cognito_client_ids.docs
      error_message = "Docs client ID must match the configured access policy."
    }
  }
  depends_on = [terraform_data.google]
}
resource "aws_cognito_user_pool_client" "app" {
  name                                 = "${local.name}-application"
  user_pool_id                         = aws_cognito_user_pool.access.id
  generate_secret                      = false
  allowed_oauth_flows_user_pool_client = true
  allowed_oauth_flows                  = ["code"]
  allowed_oauth_scopes                 = ["openid", "email", "profile"]
  supported_identity_providers         = var.google_enabled ? ["Google"] : []
  callback_urls                        = [for host in local.hosts : "https://${host}/auth/callback"]
  logout_urls                          = ["https://${local.domain}/"]
  prevent_user_existence_errors        = "ENABLED"
  enable_token_revocation              = true
  explicit_auth_flows                  = []
  access_token_validity                = 5
  id_token_validity                    = 5
  refresh_token_validity               = 1
  token_validity_units {
    access_token  = "minutes"
    id_token      = "minutes"
    refresh_token = "days"
  }
  lifecycle {
    postcondition {
      condition     = self.id == var.cognito_client_ids.application
      error_message = "Application client ID must match the configured access policy."
    }
  }
  depends_on = [terraform_data.google]
}
