resource "cloudflare_dns_record" "origin" {
  for_each   = setunion(toset(local.edge_hosts), local.portal_names)
  zone_id    = local.zone_id
  name       = each.key
  type       = "CNAME"
  content    = contains(keys(local.sites), each.key) ? "d1rptvmfjf9to0.cloudfront.net" : aws_lb.edge.dns_name
  proxied    = true
  ttl        = 1
  depends_on = [aws_ecs_service.application]
  lifecycle { prevent_destroy = true }
}
