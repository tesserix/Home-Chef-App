locals {
  legacy_domain    = "homechef-dev.tesserix.app"
  legacy_hosts     = [local.legacy_domain, "app.${local.legacy_domain}", "admin.${local.legacy_domain}", "vendors.${local.legacy_domain}", "delivery.${local.legacy_domain}", "api.${local.legacy_domain}"]
  legacy_redirects = { for index, host in local.legacy_hosts : host => { target = local.hosts[index], priority = index + 10 } }
}
data "cloudflare_zones" "fe3dr_root" { name = "fe3dr.com" }
resource "aws_route53_zone" "fe3dr" {
  name    = local.domain
  comment = "Fe3dr development; delegated from fe3dr.com"
  lifecycle { prevent_destroy = true }
}
resource "cloudflare_dns_record" "fe3dr_delegation" {
  for_each = toset(["0", "1", "2", "3"])
  zone_id  = data.cloudflare_zones.fe3dr_root.result[0].id
  name     = local.domain
  type     = "NS"
  content  = aws_route53_zone.fe3dr.name_servers[tonumber(each.key)]
  ttl      = 300
}
resource "aws_acm_certificate" "fe3dr" {
  domain_name               = local.domain
  subject_alternative_names = ["*.${local.domain}"]
  validation_method         = "DNS"
  lifecycle { create_before_destroy = true }
}
locals {
  fe3dr_validation = one([for option in aws_acm_certificate.fe3dr.domain_validation_options : option if option.domain_name == local.domain])
}
resource "aws_route53_record" "fe3dr_validation" {
  zone_id = aws_route53_zone.fe3dr.zone_id
  name    = local.fe3dr_validation.resource_record_name
  type    = local.fe3dr_validation.resource_record_type
  records = [local.fe3dr_validation.resource_record_value]
  ttl     = 60
}
resource "aws_acm_certificate_validation" "fe3dr" {
  certificate_arn         = aws_acm_certificate.fe3dr.arn
  validation_record_fqdns = [aws_route53_record.fe3dr_validation.fqdn]
  depends_on              = [cloudflare_dns_record.fe3dr_delegation]
}
resource "aws_route53_record" "fe3dr_application" {
  for_each = toset(local.hosts)
  zone_id  = aws_route53_zone.fe3dr.zone_id
  name     = each.value
  type     = "A"
  alias {
    name                   = aws_lb.edge.dns_name
    zone_id                = aws_lb.edge.zone_id
    evaluate_target_health = true
  }
}
resource "aws_lb_listener_certificate" "legacy" {
  listener_arn    = aws_lb_listener.https.arn
  certificate_arn = aws_acm_certificate.edge.arn
}
resource "aws_lb_listener_rule" "legacy_redirect" {
  for_each     = local.legacy_redirects
  listener_arn = aws_lb_listener.https.arn
  priority     = each.value.priority
  condition {
    host_header { values = [each.key] }
  }
  action {
    type = "redirect"
    redirect {
      host        = each.value.target
      port        = "443"
      protocol    = "HTTPS"
      path        = "/#{path}"
      query       = "#{query}"
      status_code = "HTTP_301"
    }
  }
}
