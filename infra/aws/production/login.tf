locals {
  login_host    = "login.${local.domain}"
  login_aliases = { "admin-login.fe3dr.com" = "admin-ios", "vendor-login.fe3dr.com" = "vendor-ios" }
}
resource "aws_acm_certificate" "login" {
  region            = "us-east-1"
  domain_name       = local.login_host
  validation_method = "DNS"
  lifecycle { prevent_destroy = true }
}
resource "cloudflare_dns_record" "login_validation" {
  zone_id = local.zone_id
  name    = trimsuffix(one(aws_acm_certificate.login.domain_validation_options).resource_record_name, ".")
  type    = "CNAME"
  content = trimsuffix(one(aws_acm_certificate.login.domain_validation_options).resource_record_value, ".")
  proxied = false
  ttl     = 300
}
resource "aws_acm_certificate_validation" "login" {
  region                  = "us-east-1"
  certificate_arn         = aws_acm_certificate.login.arn
  validation_record_fqdns = [cloudflare_dns_record.login_validation.name]
}

resource "aws_cognito_user_pool_domain" "branded" {
  domain                = local.login_host
  user_pool_id          = aws_cognito_user_pool.users.id
  managed_login_version = 1
  certificate_arn       = aws_acm_certificate_validation.login.certificate_arn
  depends_on            = [aws_cognito_user_pool_domain.login]
  lifecycle { prevent_destroy = true }
}
resource "cloudflare_dns_record" "login" {
  zone_id = local.zone_id
  name    = local.login_host
  type    = "CNAME"
  content = aws_cognito_user_pool_domain.branded.cloudfront_distribution
  proxied = false
  ttl     = 300
}
