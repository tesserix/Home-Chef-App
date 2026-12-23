locals {
  sites = {
    "fe3dr.com"          = { app = "web", pool = "customer", role = "customer", cookie = "hc_session" }
    "vendors.fe3dr.com"  = { app = "vendor", pool = "business", role = "chef", cookie = "hc_vendor" }
    "delivery.fe3dr.com" = { app = "delivery", pool = "delivery", role = "delivery", cookie = "hc_delivery" }
  }
  portal_names = toset(["vendors.fe3dr.com", "delivery.fe3dr.com", "www.fe3dr.com"])
}
resource "aws_cognito_user_pool_client" "browser" {
  for_each                             = local.sites
  name                                 = "fe3dr-production-browser-${each.value.app}"
  user_pool_id                         = aws_cognito_user_pool.users.id
  generate_secret                      = false
  explicit_auth_flows                  = ["ALLOW_REFRESH_TOKEN_AUTH"]
  allowed_oauth_flows_user_pool_client = true
  allowed_oauth_flows                  = ["code"]
  allowed_oauth_scopes                 = ["openid", "email", "profile"]
  supported_identity_providers         = ["Google"]
  callback_urls                        = ["https://${each.key}/bff/auth/callback"]
  prevent_user_existence_errors        = "ENABLED"
  enable_token_revocation              = true
  depends_on                           = [aws_cognito_identity_provider.google]
}
resource "aws_acm_certificate" "portals" {
  domain_name               = "vendors.fe3dr.com"
  subject_alternative_names = ["delivery.fe3dr.com", "www.fe3dr.com"]
  validation_method         = "DNS"
  lifecycle { create_before_destroy = true }
}
resource "cloudflare_dns_record" "portal_validation" {
  for_each = local.portal_names
  zone_id  = local.zone_id
  name     = trimsuffix(local.portal_validation[each.key].resource_record_name, ".")
  type     = "CNAME"
  content  = trimsuffix(local.portal_validation[each.key].resource_record_value, ".")
  ttl      = 300
  proxied  = false
}
locals {
  portal_validation = { for entry in aws_acm_certificate.portals.domain_validation_options : entry.domain_name => entry }
}
resource "aws_acm_certificate_validation" "portals" {
  certificate_arn         = aws_acm_certificate.portals.arn
  validation_record_fqdns = [for r in cloudflare_dns_record.portal_validation : r.name]
}
resource "aws_lb_listener_certificate" "portals" {
  listener_arn    = aws_lb_listener.https.arn
  certificate_arn = aws_acm_certificate_validation.portals.certificate_arn
}
resource "aws_lb_listener_rule" "browser_session" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 11
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["auth-bff"].arn
  }
  condition {
    host_header { values = keys(local.sites) }
  }
  condition {
    path_pattern { regex_values = ["^/bff/auth/(login|callback|logout|session|csrf|refresh)$"] }
  }
  transform {
    type = "url-rewrite"
    url_rewrite_config {
      rewrite {
        regex   = "^/bff/(.*)$"
        replace = "/$1"
      }
    }
  }
}
resource "aws_lb_listener_rule" "canonical" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 5
  action {
    type = "redirect"
    redirect {
      host        = local.domain
      status_code = "HTTP_302"
    }
  }
  condition {
    host_header { values = ["www.fe3dr.com"] }
  }
}
