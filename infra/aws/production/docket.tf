variable "assisted_onboarding" {
  description = "Enable after the production delivery stack and approved API release."
  type        = bool
  default     = false
}

# CloudFormation owns the queues and IAM bindings. Verify the account and
# queue names before exposing any worker configuration to a production task.
data "aws_cloudformation_stack" "docket" {
  count = var.assisted_onboarding ? 1 : 0
  name  = "fe3dr-production-docket"
  lifecycle {
    postcondition {
      condition = alltrue([for key, suffix in { StartUrl = "start", WorkUrl = "work" } :
        self.outputs[key] == "https://sqs.ap-south-1.amazonaws.com/838547582458/fe3dr-production-docket-${suffix}"
      ])
      error_message = "Unexpected production docket queue URLs."
    }
  }
}

locals {
  docket_environment = var.assisted_onboarding ? {
    DOCKET_START_QUEUE    = data.aws_cloudformation_stack.docket[0].outputs["StartUrl"]
    DOCKET_WORK_QUEUE     = data.aws_cloudformation_stack.docket[0].outputs["WorkUrl"]
    DOCKET_SCHEMA_RELEASE = "20261227000001"
  } : {}
}
