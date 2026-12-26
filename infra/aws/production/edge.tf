provider "cloudflare" {}
locals { zone_id = "7a32c06a2a0058376a7c4ad4b49f5a36" }

resource "aws_acm_certificate" "mobile" {
  domain_name               = local.domain
  subject_alternative_names = ["api.${local.domain}"]
  validation_method         = "DNS"
  lifecycle { prevent_destroy = true }
}

locals {
  validation = { for entry in aws_acm_certificate.mobile.domain_validation_options : entry.domain_name => entry }
  edge_hosts = [local.domain, "api.${local.domain}"]
  targets = {
    api      = { port = 8000, check = "/health/ready" }
    auth-bff = { port = 8081, check = "/healthz" }
  }
}

resource "cloudflare_dns_record" "validation" {
  for_each = toset(local.edge_hosts)
  zone_id  = local.zone_id
  name     = trimsuffix(local.validation[each.key].resource_record_name, ".")
  type     = "CNAME"
  content  = trimsuffix(local.validation[each.key].resource_record_value, ".")
  ttl      = 300
  proxied  = false
}

resource "aws_acm_certificate_validation" "mobile" {
  certificate_arn         = aws_acm_certificate.mobile.arn
  validation_record_fqdns = [for record in cloudflare_dns_record.validation : record.name]
}

data "aws_subnets" "public" {
  filter {
    name   = "vpc-id"
    values = ["vpc-025f1580efc00ec41"]
  }
  filter {
    name   = "tag:Name"
    values = ["prod-public-ap-south-1a", "prod-public-ap-south-1b"]
  }
}

resource "aws_security_group" "edge" {
  name   = "fe3dr-production-edge"
  vpc_id = "vpc-025f1580efc00ec41"
  ingress {
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  dynamic "egress" {
    for_each = merge(local.targets, { web = { port = 8080 } })
    content {
      from_port       = egress.value.port
      to_port         = egress.value.port
      protocol        = "tcp"
      security_groups = [aws_security_group.egress.id]
    }
  }
}

resource "aws_vpc_security_group_ingress_rule" "edge_to_task" {
  for_each                     = merge(local.targets, { web = { port = 8080 } })
  security_group_id            = aws_security_group.egress.id
  referenced_security_group_id = aws_security_group.edge.id
  ip_protocol                  = "tcp"
  from_port                    = each.value.port
  to_port                      = each.value.port
}

resource "aws_lb" "edge" {
  name                       = local.name
  internal                   = false
  load_balancer_type         = "application"
  subnets                    = data.aws_subnets.public.ids
  security_groups            = [aws_security_group.edge.id]
  drop_invalid_header_fields = true
  desync_mitigation_mode     = "strictest"
  enable_deletion_protection = true
  lifecycle {
    precondition {
      condition     = length(data.aws_subnets.public.ids) == 2
      error_message = "Require exactly two shared public subnets."
    }
  }
}

resource "aws_lb_target_group" "app" {
  for_each             = local.targets
  name                 = "${local.name}-${each.key}"
  port                 = each.value.port
  protocol             = "HTTP"
  target_type          = "ip"
  vpc_id               = "vpc-025f1580efc00ec41"
  deregistration_delay = 60
  health_check {
    path              = each.value.check
    matcher           = "200"
    healthy_threshold = 2
    interval          = 15
    timeout           = 5
  }
}

resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.edge.arn
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-2021-06"
  certificate_arn   = aws_acm_certificate_validation.mobile.certificate_arn
  default_action {
    type = "fixed-response"
    fixed_response {
      content_type = "text/plain"
      status_code  = "404"
    }
  }
}

resource "aws_lb_listener_rule" "session" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 10
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["auth-bff"].arn
  }
  condition {
    host_header { values = local.edge_hosts }
  }
  condition {
    path_pattern { values = ["/auth/auto-login", "/auth/session", "/auth/logout"] }
  }
}

resource "aws_lb_listener_rule" "authenticated" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 20
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["auth-bff"].arn
  }
  condition {
    host_header { values = concat(local.edge_hosts, ["vendors.fe3dr.com", "delivery.fe3dr.com"]) }
  }
  condition {
    path_pattern { values = ["/bff/api/v1/*"] }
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

resource "aws_lb_listener_rule" "guest" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 30
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["api"].arn
  }
  condition {
    host_header { values = local.edge_hosts }
  }
  condition {
    path_pattern { values = ["/api/v1/*", "/health/ready"] }
  }
  condition {
    http_request_method { values = ["GET"] }
  }
}

resource "aws_lb_listener_rule" "portal_guest" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 31
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["api"].arn
  }
  condition {
    host_header { values = ["vendors.fe3dr.com", "delivery.fe3dr.com"] }
  }
  condition {
    path_pattern { values = ["/api/v1/*", "/health/ready"] }
  }
  condition {
    http_request_method { values = ["GET"] }
  }
}

output "edge_origin" { value = aws_lb.edge.dns_name }

resource "aws_lb_listener_rule" "kitchen_images" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 32
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app["api"].arn
  }
  condition {
    host_header { values = ["api.fe3dr.com"] }
  }
  condition {
    path_pattern { values = ["/assets/chefs/*/banner/*", "/assets/chefs/*/menu/*"] }
  }
  condition {
    http_request_method { values = ["GET"] }
  }
}

variable "adopt_kitchen_images" {
  description = "Adopt the existing production listener rule. Mock providers have no live rules."
  type        = bool
  default     = true
}

import {
  for_each = var.adopt_kitchen_images ? toset(["production"]) : toset([])
  to       = aws_lb_listener_rule.kitchen_images
  id       = "arn:aws:elasticloadbalancing:ap-south-1:838547582458:listener-rule/app/fe3dr-production/6e9af38fd85e3397/21059e287c249164/2e1fdcc1d94ecf24"
}
