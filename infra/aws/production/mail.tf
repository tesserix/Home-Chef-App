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

# Only SES publishes transactional delivery events. Keep failure metadata
# private and short-lived, without forwarding messages to external recipients.
resource "aws_kms_key" "feedback" {
  description         = "Fe3dr SES feedback via SNS"
  enable_key_rotation = true
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    {
      Effect = "Allow", Principal = { AWS = "arn:aws:iam::838547582458:root" },
      Action = "kms:*", Resource = "*"
    },
    {
      Effect = "Allow", Principal = { Service = "ses.amazonaws.com" },
      Action = ["kms:GenerateDataKey*", "kms:Decrypt"], Resource = "*",
      Condition = { StringEquals = { "kms:EncryptionContext:aws:sns:topicArn" = "arn:aws:sns:ap-south-1:838547582458:${local.name}-mail-feedback" } }
    }
  ] })
}

resource "aws_sns_topic" "feedback" {
  name              = "${local.name}-mail-feedback"
  kms_master_key_id = aws_kms_key.feedback.arn
}

resource "aws_sns_topic_policy" "feedback" {
  arn = aws_sns_topic.feedback.arn
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Principal = { Service = "ses.amazonaws.com" },
    Action = "sns:Publish", Resource = aws_sns_topic.feedback.arn,
    Condition = {
      StringEquals = { "AWS:SourceAccount" = "838547582458" }
      ArnEquals    = { "AWS:SourceArn" = aws_sesv2_configuration_set.transactional.arn }
    }
  }] })
}

resource "aws_sesv2_configuration_set_event_destination" "feedback" {
  configuration_set_name = aws_sesv2_configuration_set.transactional.configuration_set_name
  event_destination_name = "transactional-feedback"
  event_destination {
    enabled              = true
    matching_event_types = ["DELIVERY", "BOUNCE", "COMPLAINT"]
    sns_destination { topic_arn = aws_sns_topic.feedback.arn }
  }
  depends_on = [aws_sns_topic_policy.feedback]
}

resource "aws_sqs_queue" "mail_failures" {
  name                      = "${local.name}-mail-failures"
  sqs_managed_sse_enabled   = true
  message_retention_seconds = 86400
}

resource "aws_sqs_queue_policy" "mail_failures" {
  queue_url = aws_sqs_queue.mail_failures.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Principal = { Service = "sns.amazonaws.com" },
    Action = "sqs:SendMessage", Resource = aws_sqs_queue.mail_failures.arn,
    Condition = { ArnEquals = { "aws:SourceArn" = aws_sns_topic.feedback.arn } }
  }] })
}

resource "aws_sns_topic_subscription" "mail_failures" {
  topic_arn           = aws_sns_topic.feedback.arn
  protocol            = "sqs"
  endpoint            = aws_sqs_queue.mail_failures.arn
  filter_policy_scope = "MessageBody"
  filter_policy       = jsonencode({ eventType = ["Bounce", "Complaint"] })
  depends_on          = [aws_sqs_queue_policy.mail_failures]
}
