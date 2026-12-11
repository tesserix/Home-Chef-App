resource "aws_wafv2_web_acl" "development" {
  name  = "${local.name}-rate-limit"
  scope = "REGIONAL"
  default_action {
    allow {}
  }
  rule {
    name     = "development-ip-rate-limit"
    priority = 1
    action {
      block {}
    }
    statement {
      rate_based_statement {
        limit              = 1000
        aggregate_key_type = "IP"
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "HomeChefDevelopmentRateLimit"
      sampled_requests_enabled   = false
    }
  }
  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = "HomeChefDevelopmentAccess"
    sampled_requests_enabled   = false
  }
}
resource "aws_wafv2_web_acl_association" "development" {
  resource_arn = aws_lb.edge.arn
  web_acl_arn  = aws_wafv2_web_acl.development.arn
}
