resource "cloudflare_dns_record" "origin" {
  for_each   = setunion(toset(local.edge_hosts), local.portal_names)
  zone_id    = local.zone_id
  name       = each.key
  type       = "CNAME"
  content    = aws_lb.edge.dns_name
  proxied    = true
  ttl        = 1
  depends_on = [aws_ecs_service.application]
  lifecycle { prevent_destroy = true }
}
