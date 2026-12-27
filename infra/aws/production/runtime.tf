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
    { Effect = "Allow", Action = ["ecr:BatchCheckLayerAvailability", "ecr:GetDownloadUrlForLayer", "ecr:BatchGetImage"], Resource = [for repo in aws_ecr_repository.images : repo.arn] },
    { Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = "${aws_cloudwatch_log_group.runtime.arn}:*" },
    { Effect = "Allow", Action = "ssm:GetParameters", Resource = local.signup_parameter_arn },
    { Effect = "Allow", Action = "secretsmanager:GetSecretValue", Resource = compact([aws_secretsmanager_secret.runtime.arn, aws_secretsmanager_secret.chef_agent.arn, var.stripe_au_test_secret_arn, var.stripe_vault_key_arn, var.push_vault_key_arn, var.fcm_sender_secret_arn]) }
  ] })
}
resource "aws_iam_role" "runtime" {
  name               = "${local.name}-runtime"
  assume_role_policy = aws_iam_role.execution.assume_role_policy
}
locals {
  stripe_au_sandbox = true
  assets_arn    = "arn:aws:s3:::${aws_s3_bucket.files["assets"].bucket}"
  documents_arn = "arn:aws:s3:::${aws_s3_bucket.files["documents"].bucket}"
}

resource "aws_iam_role_policy" "storage" {
  role = aws_iam_role.runtime.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [
    { Sid = "ApplicationMedia", Effect = "Allow", Action = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload"], Resource = concat(
      [for prefix in ["customers/*/avatar", "chefs/*/avatar", "chefs/*/profile_image", "chefs/*/kitchen", "chefs/*/banner", "chefs/*/menu", "reviews", "delivery-partners/*/photo"] : "${local.assets_arn}/${prefix}/*"],
      [for prefix in ["chefs", "delivery-partners", "orders", "expenses", "order_issues"] : "${local.documents_arn}/${prefix}/*"]
    ) },
    { Sid = "LegacyOrderPhotos", Effect = "Allow", Action = "s3:GetObject", Resource = "${local.assets_arn}/orders/*" },
    { Sid = "WriteOnlyArchives", Effect = "Allow", Action = ["s3:PutObject", "s3:AbortMultipartUpload"], Resource = "${local.documents_arn}/account-archives/*" }
  ] })
}
locals {
  name    = "fe3dr-production"
  domain  = "fe3dr.com"
  region  = "ap-south-1"
  account = "838547582458"
  hosts   = keys(local.sites)
  images = {
    api        = "sha256:d3800bc34c58deaf44fa46ecf2212f9b9bb0eab73b258b7ae0198594b594016e"
    chef-agent = "sha256:3dfb958e1bbdf9d6523ad1d6e1d1b6593e695fc0792913e67bb27d413ff38e93"
    auth-bff   = "sha256:33718d70f0a4f48b461c54ea2d9007f56639d7d1f5e2c10c9763b3c1f5783311"
  }
  signup_parameter_arn = "arn:aws:ssm:ap-south-1:838547582458:parameter/fe3dr/production/slack/signup-webhook"
  issuer               = "https://${aws_cognito_user_pool.users.endpoint}"
  app_config = jsonencode({
    platformDomain      = local.domain
    mobilePoolAllowlist = ["customer", "business", "internal", "delivery"]
    products = [{ name = "homechef", domain = local.domain, apps = concat([for host, site in local.sites : {
      name          = site.app, hosts = [host], sessionCookie = site.cookie,
      oauthClientId = aws_cognito_user_pool_client.browser[host].id,
      callbackPath  = "/bff/auth/callback", postLoginUrl = "/", postLogoutUrl = "/", authContext = site.pool, defaultRole = site.role,
      signInMethods = ["google.com"], allowedOrigins = ["https://${host}"]
      }], [{
      name             = "admin-mobile", hosts = [], authContext = "internal", defaultRole = "admin",
      oauthClientId    = aws_cognito_user_pool_client.mobile["admin-ios"].id,
      allowedEmailsEnv = "HOMECHEF_ADMIN_ALLOWED_EMAILS"
    }]) }]
  })
  log_configuration = { logDriver = "awslogs", options = { "awslogs-group" = aws_cloudwatch_log_group.runtime.name, "awslogs-region" = local.region, "awslogs-stream-prefix" = "application" } }
}
resource "aws_ecs_task_definition" "application" {
  skip_destroy             = true
  family                   = local.name
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "256"
  memory                   = "1024"
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.runtime.arn
  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
  container_definitions = jsonencode([
    {
      name              = "api", image = "${aws_ecr_repository.images["api"].repository_url}@${local.images["api"]}", essential = true,
      dependsOn         = [{ containerName = "chef-agent", condition = "HEALTHY" }]
      memoryReservation = 320, portMappings = [{ containerPort = 8000 }], logConfiguration = local.log_configuration,
      environment = [for key, value in merge(local.docket_environment, {
        CHEF_AGENT_URL              = "http://127.0.0.1:8080"
        FE3DR_LEGACY_PRICE_CLIENTS  = "true"
        FE3DR_MARKET_SEARCH         = "true"
        FE3DR_PRIVATE_OCR           = "enabled"
        STRIPE_KITCHEN_COUNTRY        = "AU"
        STRIPE_OWNER_SETUP            = "true"
        STRIPE_AU_PILOT_KITCHEN       = "2bf166b6-9eff-4eca-aae5-e69f476f07f2"
        STRIPE_AU_TEST_DIRECT_CHARGES = "true"
        STRIPE_NZ_TEST_DIRECT_CHARGES = "true"
        EMAIL_PROVIDER              = "ses"
        FROM_EMAIL                  = "noreply@${local.domain}"
        FROM_NAME                   = "Fe3dr"
        SUPER_ADMIN_EMAILS          = "samyak.rout@gmail.com"
        OTEL_EXPORTER_OTLP_ENDPOINT = "",
        PUBLIC_API_BASE_URL         = "https://api.${local.domain}", VENDOR_PORTAL_BASE_URL = "https://vendors.${local.domain}", DELIVERY_PORTAL_BASE_URL = "https://delivery.${local.domain}",
        ENVIRONMENT                 = "production", PORT = "8000", DB_HOST = data.aws_ssm_parameter.endpoint.value, DB_PORT = "5432", DB_NAME = "fe3dr_production", DB_USER = "fe3dr_app",
        DB_SSLMODE                  = "verify-full", PGSSLROOTCERT = "/app/certs/rds-global-bundle.pem", DB_MAX_OPEN_CONNS = "4", DB_MAX_IDLE_CONNS = "2",
        STORAGE_PROVIDER            = "s3", S3_PUBLIC_BUCKET = aws_s3_bucket.files["assets"].id, S3_PRIVATE_BUCKET = aws_s3_bucket.files["documents"].id,
        S3_PUBLIC_BASE_URL          = "https://api.${local.domain}/assets", AWS_REGION = local.region, REDIS_URL = "redis://${local.coordination_host}:6379",
        NATS_URL                    = "nats://${local.coordination_host}:4222", NATS_STREAM_REPLICAS = "1",
        JOBS_QUEUE_URL              = aws_sqs_queue.jobs.url,
        POSTHOG_API_KEY             = "phc_r5ckz2krfR22o73Bq842LHGn9gXLoAMdyFBdNLPqUp9Z",
        CORS_ORIGINS                = join(",", [for host in local.hosts : "https://${host}"])
      }) : { name = key, value = value }],
      secrets = concat(local.push_secrets, [
        for env, field in {
          STRIPE_KITCHEN_ID                     = "kitchen_stripe_chef"
          STRIPE_KITCHEN_ACCOUNT                = "kitchen_stripe_account"
          STRIPE_KITCHEN_SECRET                 = "kitchen_stripe_secret"
          STRIPE_KITCHEN_PUBLIC                 = "kitchen_stripe_public"
          STRIPE_KITCHEN_WEBHOOK                = "kitchen_stripe_webhook"
          STRIPE_NZ_TEST_SECRET_KEY             = "stripe_au_test_secret_key"
          STRIPE_AU_TEST_PUBLISHABLE_KEY        = "stripe_test_publishable_key"
          STRIPE_NZ_TEST_PUBLISHABLE_KEY        = "stripe_test_publishable_key"
          STRIPE_AU_TEST_CONNECT_WEBHOOK_SECRET = "stripe_au_test_connect_webhook_secret"
          STRIPE_NZ_TEST_CONNECT_WEBHOOK_SECRET = "stripe_nz_test_connect_webhook_secret"
        } : { name = env, valueFrom = "${aws_secretsmanager_secret.runtime.arn}:${field}::" }
      ], var.stripe_vault_key_arn == "" ? [{ name = "STRIPE_VAULT_KEY", valueFrom = "${aws_secretsmanager_secret.runtime.arn}:stripe_owner_vault_key::" }] : local.stripe_vault_binding, var.stripe_au_test_secret_arn != "" ? local.stripe_test_bindings : local.stripe_au_sandbox ? [{ name = "STRIPE_AU_TEST_SECRET_KEY", valueFrom = "${aws_secretsmanager_secret.runtime.arn}:stripe_au_test_secret_key::" }] : [], [{ name = "CHEF_AGENT_TOKEN", valueFrom = "${aws_secretsmanager_secret.chef_agent.arn}:token::" }, { name = "SLACK_SIGNUP_WEBHOOK", valueFrom = local.signup_parameter_arn }], [for field, env in { db_password = "DB_PASSWORD", bff_hmac_key = "BFF_INTERNAL_HMAC_KEY" } : { name = env, valueFrom = "${aws_secretsmanager_secret.runtime.arn}:${field}::" }])
    },
    {
      # The hosted release role publishes auth-bff tags in the API repository.
      name              = "auth-bff", image = "${aws_ecr_repository.images["api"].repository_url}@${local.images["auth-bff"]}", essential = true,
      memoryReservation = 128, portMappings = [{ containerPort = 8081 }], logConfiguration = local.log_configuration,
      environment = [for key, value in {
        HOMECHEF_ADMIN_ALLOWED_EMAILS  = "samyak.rout@gmail.com"
        COGNITO_ADMIN_IOS_CLIENT_ID    = aws_cognito_user_pool_client.mobile["admin-ios"].id
        COGNITO_DELIVERY_IOS_CLIENT_ID = aws_cognito_user_pool_client.mobile["delivery-ios"].id
        COGNITO_VENDOR_IOS_CLIENT_ID   = aws_cognito_user_pool_client.mobile["vendor-ios"].id
        ENV                            = "production", HTTP_PORT = "8081", PRODUCTS_CONFIG_JSON = local.app_config, PRODUCTS_CONFIG_PATH = "/tmp/products.json",
        COGNITO_ISSUER                 = local.issuer, COGNITO_CLIENT_ID = aws_cognito_user_pool_client.mobile["ios"].id, COGNITO_ANDROID_CLIENT_ID = aws_cognito_user_pool_client.mobile["android"].id, API_BASE_URL = "http://127.0.0.1:8000",
        SESSION_COOKIE_DOMAIN          = "", SESSION_MAX_AGE_HOURS = "1"
      } : { name = key, value = value }],
      secrets = [for field, env in { session_encrypt_key = "SESSION_ENCRYPT_KEY", bff_hmac_key = "BFF_INTERNAL_HMAC_KEY" } : { name = env, valueFrom = "${aws_secretsmanager_secret.runtime.arn}:${field}::" }]
    },
    {
      name              = "chef-agent"
      healthCheck = {
        command = ["CMD", "/opt/adk-venv/bin/python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz',timeout=3).close()"]
        interval = 10, timeout = 5, retries = 3, startPeriod = 45
      }
      image             = "${aws_ecr_repository.images["api"].repository_url}@${local.images["chef-agent"]}"
      memoryReservation = 256
      memory            = 512
      essential         = false
      restartPolicy     = { enabled = true, restartAttemptPeriod = 60 }
      logConfiguration  = local.log_configuration
      environment = [
        { name = "FE3DR_GATEWAY_URL", value = "https://agentgateway.tesserix.app/v1" },
        { name = "FE3DR_GATEWAY_MODEL", value = "vertex-chat" }
      ]
      secrets = [for field, env in { token = "CHEF_AGENT_TOKEN", client_id = "FE3DR_CLIENT_ID", client_secret = "FE3DR_CLIENT_SECRET" } : { name = env, valueFrom = "${aws_secretsmanager_secret.chef_agent.arn}:${field}::" }]
    }
  ])
}

data "aws_ssm_parameter" "endpoint" {
  name = "/platform/postgres/endpoint"
  lifecycle {
    postcondition {
      condition     = self.value == "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com"
      error_message = "Unexpected production database."
    }
  }
}
data "aws_ssm_parameter" "subnets" { name = "/platform/network/clients/fe3dr/private-subnet-ids" }
data "aws_ssm_parameter" "database_client" { name = "/platform/postgres/clients/fe3dr/security-group-id" }
resource "aws_security_group" "egress" {
  name   = "fe3dr-production-https"
  vpc_id = "vpc-025f1580efc00ec41"
  egress {
    protocol    = "tcp"
    from_port   = 443
    to_port     = 443
    cidr_blocks = ["0.0.0.0/0"]
  }
}

variable "database_ready" {
  type        = bool
  default     = false
  description = "Enable the private service after the dedicated database, credentials and migration approval are verified."
}
resource "aws_ecs_service" "application" {
  count                              = var.database_ready ? 1 : 0
  name                               = local.name
  cluster                            = aws_ecs_cluster.application.id
  task_definition                    = aws_ecs_task_definition.application.arn
  launch_type                        = "FARGATE"
  desired_count                      = local.api_min_tasks
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200
  wait_for_steady_state              = true
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }
  depends_on                        = [aws_iam_role_policy.invoke_ocr, aws_iam_role_policy.execution, aws_ecs_service.coordination, aws_lb_listener_rule.session, aws_lb_listener_rule.guest, aws_lb_listener_rule.authenticated]
  health_check_grace_period_seconds = 180
  dynamic "load_balancer" {
    for_each = local.targets
    content {
      target_group_arn = aws_lb_target_group.app[load_balancer.key].arn
      container_name   = load_balancer.key
      container_port   = load_balancer.value.port
    }
  }
  network_configuration {
    subnets          = split(",", data.aws_ssm_parameter.subnets.value)
    security_groups  = [aws_security_group.egress.id, data.aws_ssm_parameter.database_client.value, aws_security_group.coordination_client[0].id]
    assign_public_ip = false
  }
  lifecycle {
    prevent_destroy = true
    # Application Auto Scaling owns desired count after creation.
    ignore_changes = [desired_count]
  }
}
