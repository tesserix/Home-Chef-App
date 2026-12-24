# Scheduled jobs: EventBridge Scheduler -> SQS -> API workers. Must match cronJobs() in apps/api.
locals {
  jobs = {
    "driver-stripe-payout"        = "rate(5 minutes)"
    "weekly-statement"            = "rate(1 day)"
    "statement-catchup"           = "rate(1 hour)"
    "reconciliation"              = "rate(1 day)"
    "fssai-reminder"              = "rate(1 day)"
    "availability-resume"         = "rate(1 minute)"
    "fuel-price"                  = "rate(12 hours)"
    "kitchen-schedule"            = "rate(5 minutes)"
    "audit-retention"             = "rate(1 day)"
    "meal-plan-sweep"             = "rate(5 minutes)"
    "meal-plan-refund-deadline"   = "rate(5 minutes)"
    "meal-plan-fulfillment"       = "rate(15 minutes)"
    "group-order-sweep"           = "rate(30 minutes)"
    "easy-split-reconcile"        = "rate(30 minutes)"
    "winback-scan"                = "rate(1 day)"
    "meal-sub-orders"             = "rate(1 hour)"
    "campaign-dispatch"           = "rate(1 minute)"
    "stale-order"                 = "rate(10 minutes)"
    "order-payment-reconcile"     = "rate(5 minutes)"
    "unaccepted-order"            = "rate(5 minutes)"
    "accept-reminder"             = "rate(5 minutes)"
    "stuck-order"                 = "rate(1 hour)"
    "payout-auto-confirm"         = "rate(15 minutes)"
    "chef-stripe-payout"          = "rate(1 hour)"
    "payment-provider-purge"      = "rate(1 day)"
    "payout-reconcile"            = "rate(10 minutes)"
    "payout-status"               = "rate(2 minutes)"
    "cancellation-sweep"          = "rate(2 minutes)"
    "payout-release"              = "rate(15 minutes)"
    "meal-plan-release"           = "rate(15 minutes)"
    "meal-plan-reminder"          = "rate(30 minutes)"
    "meal-plan-advance-reconcile" = "rate(10 minutes)"
    "ledger-reconcile"            = "rate(30 minutes)"
    "account-purge"               = "rate(1 day)"
    "docs-deadline"               = "rate(1 hour)"
    "loyalty-expiry"              = "rate(1 day)"
    "reminder-sweep"              = "rate(1 minute)"
  }
}

resource "aws_sqs_queue" "jobs_dead" {
  name                      = "${local.name}-jobs-dead"
  message_retention_seconds = 1209600
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue" "jobs" {
  name                       = "${local.name}-jobs"
  visibility_timeout_seconds = 900
  message_retention_seconds  = 21600
  receive_wait_time_seconds  = 20
  sqs_managed_sse_enabled    = true
  redrive_policy             = jsonencode({ deadLetterTargetArn = aws_sqs_queue.jobs_dead.arn, maxReceiveCount = 3 })
}

resource "aws_iam_role" "scheduler" {
  name = "${local.name}-scheduler"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect    = "Allow", Principal = { Service = "scheduler.amazonaws.com" }, Action = "sts:AssumeRole",
    Condition = { StringEquals = { "aws:SourceAccount" = local.account } }
  }] })
}

resource "aws_iam_role_policy" "scheduler" {
  role   = aws_iam_role.scheduler.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Action = "sqs:SendMessage", Resource = aws_sqs_queue.jobs.arn }] })
}

resource "aws_scheduler_schedule_group" "jobs" {
  name = "${local.name}-jobs"
}

resource "aws_scheduler_schedule" "jobs" {
  for_each            = local.jobs
  name                = each.key
  group_name          = aws_scheduler_schedule_group.jobs.name
  schedule_expression = each.value
  flexible_time_window { mode = "OFF" }
  target {
    arn      = aws_sqs_queue.jobs.arn
    role_arn = aws_iam_role.scheduler.arn
    input    = jsonencode({ job = each.key })
  }
}

resource "aws_iam_role_policy" "jobs" {
  name   = "jobs"
  role   = aws_iam_role.runtime.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Action = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes"], Resource = aws_sqs_queue.jobs.arn }] })
}
