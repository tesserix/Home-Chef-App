terraform {
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.28" }
  }
}

variable "name" { type = string }
variable "account" { type = string }
variable "runtime_role" { type = string }

output "environment" {
  value = {
    DOCKET_START_QUEUE = aws_sqs_queue.docket["start"].url
    DOCKET_WORK_QUEUE  = aws_sqs_queue.docket["work"].url
  }
}
