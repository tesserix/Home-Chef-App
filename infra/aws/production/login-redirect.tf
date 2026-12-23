resource "aws_acm_certificate" "entry" {
  region                    = "us-east-1"
  domain_name               = "admin-login.fe3dr.com"
  subject_alternative_names = ["vendor-login.fe3dr.com"]
  validation_method         = "DNS"
  lifecycle { prevent_destroy = true }
}

locals {
  entry_validation = { for v in aws_acm_certificate.entry.domain_validation_options : v.domain_name => v }
}

resource "cloudflare_dns_record" "entry_validation" {
  for_each = local.login_aliases
  zone_id  = local.zone_id
  name     = trimsuffix(local.entry_validation[each.key].resource_record_name, ".")
  type     = "CNAME"
  content  = trimsuffix(local.entry_validation[each.key].resource_record_value, ".")
  proxied  = false
  ttl      = 300
}

resource "aws_acm_certificate_validation" "entry" {
  region                  = "us-east-1"
  certificate_arn         = aws_acm_certificate.entry.arn
  validation_record_fqdns = [for record in cloudflare_dns_record.entry_validation : record.name]
}

resource "aws_cloudfront_function" "entry" {
  name    = "fe3dr-production-login"
  runtime = "cloudfront-js-2.0"
  comment = "Direct each mobile login to the matching Cognito client"
  publish = true
  code    = templatefile("${path.module}/login.js.tftpl", { clients = jsonencode({ for host, key in local.login_aliases : host => aws_cognito_user_pool_client.mobile[key].id }) })
}

resource "aws_cloudfront_distribution" "entry" {
  aliases         = keys(local.login_aliases)
  enabled         = true
  is_ipv6_enabled = true
  comment         = "Fe3dr mobile sign-in redirects"
  # The viewer function always responds locally. No token exchange is proxied.
  origin {
    origin_id   = "unreachable"
    domain_name = "api.fe3dr.com"
    custom_origin_config {
      http_port              = 80
      https_port             = 443
      origin_protocol_policy = "https-only"
      origin_ssl_protocols   = ["TLSv1.2"]
    }
  }
  default_cache_behavior {
    target_origin_id       = "unreachable"
    viewer_protocol_policy = "https-only"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
    cache_policy_id        = "4135ea2d-6df8-44a3-9df3-4b5a84be39ad"
    function_association {
      event_type   = "viewer-request"
      function_arn = aws_cloudfront_function.entry.arn
    }
  }
  restrictions {
    geo_restriction { restriction_type = "none" }
  }
  viewer_certificate {
    acm_certificate_arn      = aws_acm_certificate_validation.entry.certificate_arn
    ssl_support_method       = "sni-only"
    minimum_protocol_version = "TLSv1.2_2021"
  }
  lifecycle { prevent_destroy = true }
}
resource "cloudflare_dns_record" "login_redirect" {
  for_each = local.login_aliases
  zone_id  = local.zone_id
  name     = each.key
  type     = "CNAME"
  content  = aws_cloudfront_distribution.entry.domain_name
  proxied  = false
  ttl      = 300
}
