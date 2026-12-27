resource "aws_sqs_queue" "docket_dead" {
  name                      = "${var.name}-docket-dead"
  message_retention_seconds = 1209600
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue" "docket" {
  for_each                   = toset(["start", "work"])
  name                       = "${var.name}-docket-${each.key}"
  sqs_managed_sse_enabled    = true
  visibility_timeout_seconds = 60
  message_retention_seconds  = 21600
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.docket_dead.arn
    maxReceiveCount     = 4
  })
}

resource "aws_iam_role_policy" "docket_runtime" {
  role  = var.runtime_role
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = "sqs:SendMessage", Resource = aws_sqs_queue.docket["start"].arn },
    { Effect = "Allow", Action = ["sqs:ReceiveMessage", "sqs:DeleteMessage"], Resource = aws_sqs_queue.docket["work"].arn }
  ] })
}

resource "aws_iam_role" "docket" {
  for_each = toset(["pipes", "states"])
  name     = "${var.name}-docket-${each.key}"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Principal = { Service = "${each.key}.amazonaws.com" }, Action = "sts:AssumeRole",
    Condition = { StringEquals = { "aws:SourceAccount" = var.account } }
  }] })
}

resource "aws_iam_role_policy" "docket_states" {
  role  = aws_iam_role.docket["states"].id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Action = "sqs:SendMessage", Resource = aws_sqs_queue.docket["work"].arn
  }] })
}

# A single checkpoint, plus one delayed recovery delivery. Both carry only
# the same opaque docket ID and revision. The database fences late deliveries.
resource "aws_sfn_state_machine" "docket" {
  name       = "${var.name}-docket"
  role_arn   = aws_iam_role.docket["states"].arn
  type       = "STANDARD"
  depends_on = [aws_iam_role_policy.docket_states]
  definition = jsonencode({
    StartAt = "Dispatch"
    States = {
      Dispatch = {
        Type = "Task", Resource = "arn:aws:states:::sqs:sendMessage"
        Parameters = { QueueUrl = aws_sqs_queue.docket["work"].url, "MessageBody.$" = "States.JsonToString($[0])" }
        Retry      = [{ ErrorEquals = ["States.ALL"], IntervalSeconds = 2, MaxAttempts = 3, BackoffRate = 2 }]
        ResultPath = null
        Next       = "GracePeriod"
      }
      GracePeriod = { Type = "Wait", Seconds = 40, Next = "Recover" }
      Recover = {
        Type = "Task", Resource = "arn:aws:states:::sqs:sendMessage"
        Parameters = { QueueUrl = aws_sqs_queue.docket["work"].url, "MessageBody.$" = "States.JsonToString($[0])" }
        End        = true
      }
    }
  })
}

resource "aws_iam_role_policy" "docket_pipe" {
  role  = aws_iam_role.docket["pipes"].id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes"], Resource = aws_sqs_queue.docket["start"].arn },
    { Effect = "Allow", Action = "states:StartExecution", Resource = aws_sfn_state_machine.docket.arn }
  ] })
}

resource "aws_pipes_pipe" "docket" {
  name       = "${var.name}-docket"
  role_arn   = aws_iam_role.docket["pipes"].arn
  source     = aws_sqs_queue.docket["start"].arn
  target     = aws_sfn_state_machine.docket.arn
  depends_on = [aws_iam_role_policy.docket_pipe]
  source_parameters {
    sqs_queue_parameters { batch_size = 1 }
  }
  target_parameters {
    input_template = "{\"id\":<$.body.id>,\"revision\":<$.body.revision>}"
    step_function_state_machine_parameters { invocation_type = "FIRE_AND_FORGET" }
  }
}
