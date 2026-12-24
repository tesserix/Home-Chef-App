resource "aws_ecr_repository" "images" {
  for_each             = toset(["api", "auth-bff", "web", "chef-agent"])
  name                 = "fe3dr-production/${each.key}"
  image_tag_mutability = "IMMUTABLE"
  image_scanning_configuration { scan_on_push = true }
  lifecycle { prevent_destroy = true }
}

resource "aws_cognito_user_pool" "users" {
  name                = "fe3dr-production-users"
  user_pool_tier      = "LITE"
  deletion_protection = "ACTIVE"
  admin_create_user_config { allow_admin_create_user_only = true }
  username_configuration { case_sensitive = false }
  auto_verified_attributes = ["email"]
  user_attribute_update_settings { attributes_require_verification_before_update = ["email"] }
  lifecycle { prevent_destroy = true }
}

resource "aws_cognito_user_pool_domain" "login" {
  domain                = "fe3dr-production-838547582458"
  user_pool_id          = aws_cognito_user_pool.users.id
  managed_login_version = 1
}
data "aws_ssm_parameter" "waf" {
  name = "/platform/waf/cognito-web-acl-arn"
}
resource "aws_wafv2_web_acl_association" "users" {
  resource_arn = aws_cognito_user_pool.users.arn
  web_acl_arn  = data.aws_ssm_parameter.waf.value
}

output "issuer" { value = "https://${aws_cognito_user_pool.users.endpoint}" }
output "domain" { value = "https://${aws_cognito_user_pool_domain.login.domain}.auth.ap-south-1.amazoncognito.com" }
