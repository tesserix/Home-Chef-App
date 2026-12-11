data "cloudflare_zones" "root" { name = "tesserix.app" }
resource "aws_route53_zone" "development" {
  name    = local.legacy_domain
  comment = "HomeChef development only; delegated from Cloudflare"
  lifecycle { prevent_destroy = true }
}
resource "cloudflare_dns_record" "delegation" {
  for_each = toset(["0", "1", "2", "3"])
  zone_id  = data.cloudflare_zones.root.result[0].id
  name     = local.legacy_domain
  type     = "NS"
  content  = aws_route53_zone.development.name_servers[tonumber(each.key)]
  ttl      = 300
}
resource "aws_acm_certificate" "edge" {
  domain_name               = local.legacy_domain
  subject_alternative_names = ["*.${local.legacy_domain}"]
  validation_method         = "DNS"
  lifecycle { create_before_destroy = true }
}
# ACM uses the same validation CNAME for the apex and its wildcard.
locals {
  apex_validation = one([for option in aws_acm_certificate.edge.domain_validation_options : option if option.domain_name == local.legacy_domain])
}
resource "aws_route53_record" "validation" {
  zone_id = aws_route53_zone.development.zone_id
  name    = local.apex_validation.resource_record_name
  type    = local.apex_validation.resource_record_type
  records = [local.apex_validation.resource_record_value]
  ttl     = 60
}
resource "aws_acm_certificate_validation" "edge" {
  certificate_arn         = aws_acm_certificate.edge.arn
  validation_record_fqdns = [aws_route53_record.validation.fqdn]
  depends_on              = [cloudflare_dns_record.delegation]
}
resource "aws_lb" "edge" {
  name                       = "homechef-development"
  load_balancer_type         = "application"
  internal                   = false
  security_groups            = [aws_security_group.edge.id]
  subnets                    = split(",", data.aws_ssm_parameter.public_subnets.value)
  drop_invalid_header_fields = true
  desync_mitigation_mode     = "strictest"
  enable_deletion_protection = true
  idle_timeout               = 120
}
resource "aws_lb_target_group" "runtime" {
  name                 = "homechef-development"
  vpc_id               = data.aws_vpc.shared.id
  target_type          = "ip"
  protocol             = "HTTP"
  port                 = 8080
  deregistration_delay = 30
  health_check {
    path                = "/healthz"
    port                = "traffic-port"
    matcher             = "200"
    interval            = 30
    timeout             = 5
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}
resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.edge.arn
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-2021-06"
  certificate_arn   = aws_acm_certificate_validation.fe3dr.certificate_arn
  default_action {
    type = "fixed-response"
    fixed_response {
      status_code  = "403"
      content_type = "text/plain"
      message_body = "Unknown development host"
    }
  }
}
resource "aws_lb_listener_rule" "docs" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 1
  condition {
    host_header { values = ["api.${local.domain}"] }
  }
  condition {
    path_pattern { values = ["/docs", "/docs/*", "/oauth2/idpresponse"] }
  }
  dynamic "action" {
    for_each = var.google_enabled ? [true] : []
    content {
      type  = "authenticate-cognito"
      order = 1
      authenticate_cognito {
        user_pool_arn                       = aws_cognito_user_pool.access.arn
        user_pool_client_id                 = aws_cognito_user_pool_client.edge.id
        user_pool_domain                    = aws_cognito_user_pool_domain.access.domain
        authentication_request_extra_params = { identity_provider = "Google" }
        on_unauthenticated_request          = "authenticate"
        scope                               = "openid email profile"
        session_timeout                     = 3600
        session_cookie_name                 = "HomeChefDevelopmentAccess"
      }
    }
  }
  dynamic "action" {
    for_each = var.google_enabled ? [true] : []
    content {
      type             = "forward"
      order            = 2
      target_group_arn = aws_lb_target_group.runtime.arn
    }
  }
  dynamic "action" {
    for_each = var.google_enabled ? [] : [true]
    content {
      type = "fixed-response"
      fixed_response {
        status_code  = "403"
        content_type = "text/plain"
        message_body = "Documentation authentication is not configured"
      }
    }
  }
}
resource "aws_lb_listener_rule" "application" {
  depends_on   = [aws_lb_listener_rule.docs]
  for_each     = toset(local.hosts)
  listener_arn = aws_lb_listener.https.arn
  priority     = 100 + index(local.hosts, each.value)
  condition {
    host_header { values = [each.value] }
  }
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.runtime.arn
  }
}

resource "aws_route53_record" "application" {
  for_each = toset(local.legacy_hosts)
  zone_id  = aws_route53_zone.development.zone_id
  name     = each.value
  type     = "A"
  alias {
    name                   = aws_lb.edge.dns_name
    zone_id                = aws_lb.edge.zone_id
    evaluate_target_health = true
  }
}
