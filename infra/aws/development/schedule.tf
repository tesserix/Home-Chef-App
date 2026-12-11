resource "aws_scheduler_schedule_group" "homechef" { name = local.name }
resource "aws_iam_role" "shutdown" {
  name               = "${local.name}-shutdown"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Principal = { Service = "scheduler.amazonaws.com" }, Action = "sts:AssumeRole", Condition = { StringEquals = { "aws:SourceAccount" = local.account }, ArnEquals = { "aws:SourceArn" = aws_scheduler_schedule_group.homechef.arn } } }] })
}
resource "aws_iam_role_policy" "shutdown" {
  role   = aws_iam_role.shutdown.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Action = "ecs:UpdateService", Resource = aws_ecs_service.application.id }] })
}
resource "aws_scheduler_schedule" "midnight" {
  name                         = "${local.name}-midnight-aest"
  group_name                   = aws_scheduler_schedule_group.homechef.name
  description                  = "Stop only HomeChef compute at fixed midnight AEST (UTC+10); shared RDS/VPC/NAT are untouched"
  schedule_expression          = "cron(0 14 * * ? *)"
  schedule_expression_timezone = "Etc/UTC"
  flexible_time_window { mode = "OFF" }
  target {
    arn      = "arn:aws:scheduler:::aws-sdk:ecs:updateService"
    role_arn = aws_iam_role.shutdown.arn
    input    = jsonencode({ Cluster = aws_ecs_cluster.application.arn, Service = aws_ecs_service.application.name, DesiredCount = 0 })
    retry_policy {
      maximum_event_age_in_seconds = 300
      maximum_retry_attempts       = 2
    }
  }
  depends_on = [aws_iam_role_policy.shutdown]
}
output "application_urls" { value = [for host in local.hosts : "https://${host}"] }
output "openapi_url" { value = "https://api.${local.domain}/docs/" }
output "google_callback" { value = "https://${aws_cognito_user_pool_domain.access.domain}.auth.${local.region}.amazoncognito.com/oauth2/idpresponse" }
output "cognito_pool_id" { value = aws_cognito_user_pool.access.id }
output "google_secret_arn" { value = aws_secretsmanager_secret.google.arn }
output "runtime_secret_arn" { value = aws_secretsmanager_secret.runtime.arn }
output "repositories" { value = { for key, repo in aws_ecr_repository.application : key => repo.repository_url } }
output "subnet_ids" { value = [for subnet in aws_subnet.private : subnet.id] }
output "shutdown_utc" { value = "14:00 UTC daily = 00:00 AEST (fixed UTC+10)" }
