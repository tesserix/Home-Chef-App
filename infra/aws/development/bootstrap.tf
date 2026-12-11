locals {
  bootstrap_master_secret = "arn:aws:secretsmanager:ap-south-1:737498657979:secret:rds!db-355afd29-5b29-4c55-b93f-262f9ee77803-cfkPhv"
}
resource "aws_iam_role" "bootstrap_execution" {
  name               = "${local.name}-bootstrap-execution"
  assume_role_policy = aws_iam_role.execution.assume_role_policy
}
resource "aws_iam_role_policy" "bootstrap_execution" {
  role = aws_iam_role.bootstrap_execution.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = "ecr:GetAuthorizationToken", Resource = "*" },
    { Effect = "Allow", Action = ["ecr:BatchCheckLayerAvailability", "ecr:GetDownloadUrlForLayer", "ecr:BatchGetImage"], Resource = aws_ecr_repository.application["database-bootstrap"].arn },
    { Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = "${aws_cloudwatch_log_group.runtime.arn}:*" },
    { Effect = "Allow", Action = "secretsmanager:GetSecretValue", Resource = [local.bootstrap_master_secret, aws_secretsmanager_secret.runtime.arn] }
  ] })
}
resource "aws_iam_role" "bootstrap" {
  name               = "${local.name}-bootstrap"
  assume_role_policy = aws_iam_role.execution.assume_role_policy
}
resource "aws_ecs_task_definition" "bootstrap" {
  skip_destroy             = true
  family                   = "${local.name}-database-bootstrap"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "256"
  memory                   = "512"
  execution_role_arn       = aws_iam_role.bootstrap_execution.arn
  task_role_arn            = aws_iam_role.bootstrap.arn
  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
  container_definitions = jsonencode([{
    name             = "bootstrap", image = "${aws_ecr_repository.application["database-bootstrap"].repository_url}:${var.image_tag}", essential = true,
    logConfiguration = local.log_configuration,
    environment = [for key, value in {
      PGHOST        = data.aws_db_instance.shared.address, PGPORT = "5432", PGDATABASE = "postgres", PGSSLMODE = "verify-full",
      PGSSLROOTCERT = "/app/certs/rds-global-bundle.pem", AWS_REGION = local.region
    } : { name = key, value = value }],
    secrets = [
      { name = "PGUSER", valueFrom = "${local.bootstrap_master_secret}:username::" },
      { name = "PGPASSWORD", valueFrom = "${local.bootstrap_master_secret}:password::" },
      { name = "HOMECHEF_APP_DB_PASSWORD", valueFrom = "${aws_secretsmanager_secret.runtime.arn}:db_password::" }
    ]
  }])
}
