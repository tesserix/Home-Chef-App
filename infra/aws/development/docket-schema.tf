variable "docket_schema_api_digest" {
  description = "Scanned API digest for the separate development schema task. Empty leaves provisioning off."
  type        = string
  default     = ""
  validation {
    condition     = var.docket_schema_api_digest == "" || can(regex("^sha256:[a-f0-9]{64}$", var.docket_schema_api_digest))
    error_message = "Use the immutable API digest from the hosted development build."
  }
}

resource "aws_ecs_task_definition" "docket_schema" {
  count                    = var.docket_schema_api_digest == "" ? 0 : 1
  family                   = "${local.name}-docket-schema"
  skip_destroy             = true
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "256"
  memory                   = "512"
  execution_role_arn       = aws_iam_role.execution.arn
  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
  container_definitions = jsonencode([{
    name             = "schema"
    image            = "${aws_ecr_repository.application["api"].repository_url}@${var.docket_schema_api_digest}"
    essential        = true
    entryPoint       = ["/usr/local/bin/docket-schema"]
    command          = ["apply-development-20261227000001"]
    logConfiguration = local.log_configuration
    environment      = [{ name = "AWS_REGION", value = local.region }]
    secrets          = [{ name = "PGPASSWORD", valueFrom = "${aws_secretsmanager_secret.runtime.arn}:db_password::" }]
  }])
}

resource "aws_iam_role" "docket_schema" {
  count              = length(aws_ecs_task_definition.docket_schema)
  name               = "${local.name}-docket-schema"
  assume_role_policy = aws_iam_role.github_build.assume_role_policy
}

resource "aws_iam_role_policy" "docket_schema" {
  count = length(aws_ecs_task_definition.docket_schema)
  role  = aws_iam_role.docket_schema[0].id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = "ecs:DescribeServices", Resource = "arn:aws:ecs:${local.region}:${local.account}:service/${local.name}/${local.name}" },
      { Effect = "Allow", Action = "ecs:DescribeTasks", Resource = "arn:aws:ecs:${local.region}:${local.account}:task/${local.name}/*" },
      { Effect = "Allow", Action = "ecs:DescribeTaskDefinition", Resource = aws_ecs_task_definition.docket_schema[0].arn },
      { Effect = "Allow", Action = "ecs:RunTask", Resource = aws_ecs_task_definition.docket_schema[0].arn,
        Condition = { ArnEquals = { "ecs:cluster" = aws_ecs_cluster.application.arn } }
      },
      { Effect = "Allow", Action = "iam:PassRole", Resource = aws_iam_role.execution.arn,
        Condition = { StringEquals = { "iam:PassedToService" = "ecs-tasks.amazonaws.com" } }
      }
    ]
  })
}
