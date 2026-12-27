resource "aws_ecs_cluster" "application" {
  name = local.name
  setting {
    name  = "containerInsights"
    value = "disabled"
  }
}
resource "aws_cloudwatch_log_group" "runtime" {
  name              = "/ecs/${local.name}"
  retention_in_days = 7
}
resource "aws_iam_role" "execution" {
  name               = "${local.name}-execution"
  assume_role_policy = jsonencode({ Version = "2012-10-17", Statement = [{ Effect = "Allow", Principal = { Service = "ecs-tasks.amazonaws.com" }, Action = "sts:AssumeRole" }] })
}
resource "aws_iam_role_policy" "execution" {
  role = aws_iam_role.execution.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = "ecr:GetAuthorizationToken", Resource = "*" },
    { Effect = "Allow", Action = ["ecr:BatchCheckLayerAvailability", "ecr:GetDownloadUrlForLayer", "ecr:BatchGetImage"], Resource = [for repo in aws_ecr_repository.application : repo.arn] },
    { Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = "${aws_cloudwatch_log_group.runtime.arn}:*" },
    { Effect = "Allow", Action = "secretsmanager:GetSecretValue", Resource = aws_secretsmanager_secret.runtime.arn }
  ] })
}
resource "aws_iam_role" "runtime" {
  name               = "${local.name}-runtime"
  assume_role_policy = aws_iam_role.execution.assume_role_policy
}
resource "aws_iam_role_policy" "storage" {
  role = aws_iam_role.runtime.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Effect = "Allow", Action = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload"], Resource = [for bucket in aws_s3_bucket.files : "${bucket.arn}/*"] },
    { Effect = "Allow", Action = "s3:ListBucket", Resource = [for bucket in aws_s3_bucket.files : bucket.arn] }
  ] })
}
locals {
  stripe_market_fields = { for pair in setproduct(var.stripe_markets_ready, ["secret_key", "publishable_key", "webhook_secret", "key_id", "test_secret_key", "test_publishable_key", "test_webhook_secret", "test_key_id"]) : "stripe_${lower(pair[0])}_${pair[1]}" => "STRIPE_${pair[0]}_${upper(pair[1])}" }
  issuer               = "https://cognito-idp.${local.region}.amazonaws.com/${aws_cognito_user_pool.access.id}"
  app_config = jsonencode({
    platformDomain      = local.domain
    mobilePoolAllowlist = ["customer", "business", "internal"]
    products = [{ name = "homechef", domain = local.domain, apps = [for app in [
      { name = "web", hosts = [local.domain, "app.${local.domain}"], cookie = "hc_dev_session", pool = "customer", role = "customer" },
      { name = "admin-portal", hosts = ["admin.${local.domain}", "api.${local.domain}"], cookie = "hc_dev_admin_session", pool = "internal", role = "admin" },
      { name = "vendor-portal", hosts = ["vendors.${local.domain}"], cookie = "hc_dev_vendor_session", pool = "business", role = "chef" },
      { name = "delivery-portal", hosts = ["delivery.${local.domain}"], cookie = "hc_dev_delivery_session", pool = "business", role = "delivery" }
      ] : {
      name          = app.name, hosts = app.hosts, oauthClientId = aws_cognito_user_pool_client.app.id, sessionCookie = app.cookie,
      callbackPath  = "/auth/callback", postLoginUrl = "/", postLogoutUrl = "/", authContext = app.pool, defaultRole = app.role,
      signInMethods = ["google.com"], allowedEmailsEnv = app.pool == "internal" ? "HOMECHEF_ADMIN_ALLOWED_EMAILS" : "", allowedOrigins = [for host in app.hosts : "https://${host}"]
    }] }]
  })
  log_configuration = { logDriver = "awslogs", options = { "awslogs-group" = aws_cloudwatch_log_group.runtime.name, "awslogs-region" = local.region, "awslogs-stream-prefix" = "application" } }
}
resource "aws_ecs_task_definition" "application" {
  skip_destroy             = true
  family                   = local.name
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "512"
  memory                   = "2048"
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.runtime.arn
  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
  container_definitions = jsonencode(concat([
    {
      name              = "api", image = "${aws_ecr_repository.application["api"].repository_url}:${var.image_tag}", essential = true,
      memoryReservation = 512, portMappings = [{ containerPort = 8000 }], logConfiguration = local.log_configuration,
      environment = [for key, value in merge(local.onboarding_environment, {
        OTEL_EXPORTER_OTLP_ENDPOINT = "",
        PUBLIC_API_BASE_URL         = "https://api.${local.domain}", VENDOR_PORTAL_BASE_URL = "https://vendors.${local.domain}", DELIVERY_PORTAL_BASE_URL = "https://delivery.${local.domain}",
        ENVIRONMENT                 = "production", PORT = "8000", DB_HOST = data.aws_db_instance.shared.address, DB_PORT = "5432", DB_NAME = "homechef_development", DB_USER = "homechef_app",
        DB_SSLMODE                  = "verify-full", PGSSLROOTCERT = "/app/certs/rds-global-bundle.pem", DB_MAX_OPEN_CONNS = "8", DB_MAX_IDLE_CONNS = "2",
        STORAGE_PROVIDER            = "s3", S3_PUBLIC_BUCKET = aws_s3_bucket.files["assets"].id, S3_PRIVATE_BUCKET = aws_s3_bucket.files["documents"].id,
        S3_PUBLIC_BASE_URL          = "https://api.${local.domain}/assets", AWS_REGION = local.region, REDIS_URL = "redis://127.0.0.1:6379",
        NATS_URL                    = "nats://127.0.0.1:4222", NATS_STREAM_REPLICAS = "1",
        CORS_ORIGINS                = join(",", [for host in local.hosts : "https://${host}"])
      }) : { name = key, value = value }],
      secrets = [for field, env in merge(local.onboarding_secrets, { db_password = "DB_PASSWORD", bff_hmac_key = "BFF_INTERNAL_HMAC_KEY" }, var.stripe_credentials_ready ? { stripe_secret_key = "STRIPE_SECRET_KEY", stripe_publishable_key = "STRIPE_PUBLISHABLE_KEY", stripe_webhook_secret = "STRIPE_WEBHOOK_SECRET", stripe_key_id = "STRIPE_KEY_ID", stripe_test_secret_key = "STRIPE_TEST_SECRET_KEY", stripe_test_publishable_key = "STRIPE_TEST_PUBLISHABLE_KEY", stripe_test_webhook_secret = "STRIPE_TEST_WEBHOOK_SECRET", stripe_test_key_id = "STRIPE_TEST_KEY_ID" } : {}) : { name = env, valueFrom = "${aws_secretsmanager_secret.runtime.arn}:${field}::" }]
    },
    {
      name              = "auth-bff", image = "${aws_ecr_repository.application["auth-bff"].repository_url}:${var.image_tag}", essential = true,
      memoryReservation = 128, portMappings = [{ containerPort = 8081 }], logConfiguration = local.log_configuration,
      environment = [for key, value in {
        ENV                   = "development", HTTP_PORT = "8081", PRODUCTS_CONFIG_JSON = local.app_config, PRODUCTS_CONFIG_PATH = "/tmp/products.json",
        COGNITO_ISSUER        = local.issuer, COGNITO_CLIENT_ID = aws_cognito_user_pool_client.app.id, API_BASE_URL = "http://127.0.0.1:8000",
        SESSION_COOKIE_DOMAIN = ".${local.domain}", SESSION_MAX_AGE_HOURS = "1", HOMECHEF_ADMIN_ALLOWED_EMAILS = join(",", local.emails)
      } : { name = key, value = value }],
      secrets = [for field, env in { session_encrypt_key = "SESSION_ENCRYPT_KEY", bff_hmac_key = "BFF_INTERNAL_HMAC_KEY" } : { name = env, valueFrom = "${aws_secretsmanager_secret.runtime.arn}:${field}::" }]
    },
    {
      name              = "edge", image = "${aws_ecr_repository.application["edge"].repository_url}:${var.image_tag}", essential = true,
      memoryReservation = 64, portMappings = [{ containerPort = 8080 }], logConfiguration = local.log_configuration,
      dependsOn         = [{ containerName = "api", condition = "START" }, { containerName = "auth-bff", condition = "START" }]
    },
    {
      name    = "cache", image = "valkey/valkey:9-alpine@sha256:ae04a5023e8dcdcf6aee74542ca38e1e55769bad888e7b2fb99c232b6a63b21a", essential = false, memoryReservation = 128,
      command = ["valkey-server", "--maxmemory", "128mb", "--maxmemory-policy", "allkeys-lru", "--save", "", "--appendonly", "no"], logConfiguration = local.log_configuration
    },
    {
      name    = "events", image = "nats:2-alpine@sha256:558394a23dd3c36f2d3a64b51865fd09908010e80a542cea5e75c2af543ed62a", essential = false, memoryReservation = 64,
      command = ["-js", "-m", "8222", "--store_dir", "/tmp/nats"], logConfiguration = local.log_configuration
    }
  ], local.onboarding_containers))
}
resource "aws_ecs_service" "application" {
  name                               = local.name
  cluster                            = aws_ecs_cluster.application.id
  task_definition                    = aws_ecs_task_definition.application.arn
  launch_type                        = "FARGATE"
  desired_count                      = var.start_service ? 1 : 0
  deployment_minimum_healthy_percent = 0
  deployment_maximum_percent         = 100
  health_check_grace_period_seconds  = 300
  deployment_circuit_breaker {
    enable   = true
    rollback = false
  }
  network_configuration {
    subnets          = [for subnet in aws_subnet.private : subnet.id]
    security_groups  = [aws_security_group.runtime.id]
    assign_public_ip = false
  }
  load_balancer {
    target_group_arn = aws_lb_target_group.runtime.arn
    container_name   = "edge"
    container_port   = 8080
  }
  lifecycle { ignore_changes = [desired_count] }
  depends_on = [aws_lb_listener.https, aws_route.shared_nat]
}
