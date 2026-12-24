# No credential values pass through Terraform. The deployment operator seeds
# this once using the dedicated Fe3dr Cognito workload in Platform.
resource "aws_secretsmanager_secret" "chef_agent" {
  name = "/fe3dr/production/chef-agent"
  lifecycle { prevent_destroy = true }
}
resource "aws_cloudformation_stack" "market" {
  name          = "fe3dr-production-menu-market"
  capabilities  = ["CAPABILITY_IAM"]
  template_body = file("${path.module}/../../chef-assist/market.yaml")
  parameters    = { ScheduleState = "ENABLED" }
}

# The agent shares only the API's task network and has no exposed listener.
# Market lookups run separately so slow references cannot block a photo.
resource "aws_iam_role" "menu_market" {
  name               = "fe3dr-production-menu-market"
  assume_role_policy = aws_iam_role.execution.assume_role_policy
}

resource "aws_iam_role_policy" "menu_market" {
  role = aws_iam_role.menu_market.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{
    Effect = "Allow", Action = ["sqs:ReceiveMessage", "sqs:DeleteMessage"], Resource = aws_cloudformation_stack.market.outputs["QueueArn"]
  }] })
}

resource "aws_ecs_task_definition" "menu_market" {
  family                   = "fe3dr-production-menu-market"
  skip_destroy             = true
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "256"
  memory                   = "512"
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.menu_market.arn
  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
  container_definitions = jsonencode([{
    name             = "menu-market"
    image            = "${aws_ecr_repository.images["api"].repository_url}@${local.images["api"]}"
    entryPoint       = ["/usr/local/bin/menu-market"]
    essential        = true
    logConfiguration = local.log_configuration
    environment = [for key, value in {
      MENU_MARKET_QUEUE_URL = aws_cloudformation_stack.market.outputs["QueueUrl"]
      PGHOST                = data.aws_ssm_parameter.endpoint.value, PGUSER = "fe3dr_app", PGDATABASE = "fe3dr_production",
      PGSSLMODE             = "verify-full", PGSSLROOTCERT = "/app/certs/rds-global-bundle.pem", AWS_REGION = local.region
    } : { name = key, value = value }]
    secrets = [{ name = "PGPASSWORD", valueFrom = "${aws_secretsmanager_secret.runtime.arn}:db_password::" }]
  }])
}

resource "aws_ecs_service" "menu_market" {
  count                 = var.database_ready ? 1 : 0
  name                  = "fe3dr-production-menu-market"
  cluster               = aws_ecs_cluster.application.id
  task_definition       = aws_ecs_task_definition.menu_market.arn
  launch_type           = "FARGATE"
  desired_count         = 1
  wait_for_steady_state = true
  depends_on            = [aws_iam_role_policy.menu_market, aws_iam_role_policy.execution]
  network_configuration {
    subnets          = split(",", data.aws_ssm_parameter.subnets.value)
    security_groups  = [aws_security_group.egress.id, data.aws_ssm_parameter.database_client.value]
    assign_public_ip = false
  }
}
