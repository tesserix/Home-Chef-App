mock_provider "aws" {}

variables {
  name         = "homechef-development"
  account      = "737498657979"
  runtime_role = "homechef-development-runtime"
}

run "isolated_delivery" {
  command = plan
  assert {
    condition     = length(aws_sqs_queue.docket) == 2 && aws_sqs_queue.docket["start"].name != aws_sqs_queue.docket["work"].name && alltrue([for queue in aws_sqs_queue.docket : queue.sqs_managed_sse_enabled && queue.visibility_timeout_seconds > 40])
    error_message = "Start and worker messages need isolated encrypted queues and visibility beyond recovery."
  }
  assert {
    condition     = aws_sfn_state_machine.docket.type == "STANDARD" && aws_sqs_queue.docket_dead.message_retention_seconds == 1209600
    error_message = "Checkpoint dispatch requires a durable workflow and recovery queue."
  }
}
