resource "aws_sesv2_configuration_set" "transactional" {
  configuration_set_name = local.name
  # SES returns the default shared pool as an empty delivery options block.
  delivery_options {}
  reputation_options { reputation_metrics_enabled = true }
  suppression_options { suppressed_reasons = ["BOUNCE", "COMPLAINT"] }
}

resource "aws_sesv2_email_identity" "mail" {
  dkim_signing_attributes { next_signing_key_length = "RSA_2048_BIT" }
  email_identity         = local.domain
  configuration_set_name = aws_sesv2_configuration_set.transactional.configuration_set_name
}

resource "cloudflare_dns_record" "dkim" {
  count   = 3
  zone_id = local.zone_id
  name    = "${tolist(aws_sesv2_email_identity.mail.dkim_signing_attributes[0].tokens)[count.index]}._domainkey.${local.domain}"
  type    = "CNAME"
  content = "${tolist(aws_sesv2_email_identity.mail.dkim_signing_attributes[0].tokens)[count.index]}.dkim.amazonses.com"
  proxied = false
  ttl     = 300
}

resource "aws_iam_role_policy" "mail" {
  name = "fe3dr-transactional-email"
  role = aws_iam_role.runtime.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect    = "Allow", Action = "ses:SendEmail",
    Resource  = [aws_sesv2_email_identity.mail.arn, aws_sesv2_configuration_set.transactional.arn],
    Condition = { StringEquals = { "ses:FromAddress" = "noreply@${local.domain}" } }
  }] })
}
