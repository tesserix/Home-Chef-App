variables {
  adopt_ocr_worker = false
  assisted_onboarding = false
}

mock_provider "cloudflare" {}
mock_provider "aws" {
  mock_resource "aws_sesv2_email_identity" {
    override_during = plan
    defaults        = { dkim_signing_attributes = { tokens = ["one", "two", "three"] } }
  }
  mock_data "aws_subnets" {
    defaults = { ids = ["subnet-11111111111111111", "subnet-22222222222222222"] }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { value = "arn:aws:wafv2:ap-south-1:838547582458:regional/webacl/test/00000000-0000-0000-0000-000000000000" }
  }
}
run "private_identity" {
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  command = plan
  assert {
    condition     = aws_cognito_user_pool.users.deletion_protection == "ACTIVE" && aws_cognito_user_pool.users.admin_create_user_config[0].allow_admin_create_user_only
    error_message = "Protect the directory and disable password signup."
  }
  assert {
    condition     = alltrue([for r in aws_ecr_repository.images : r.image_tag_mutability == "IMMUTABLE" && r.image_scanning_configuration[0].scan_on_push])
    error_message = "Require immutable scanned images."
  }
}

run "federated_mobile" {
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  command = plan
  variables {
    federation_ready = true
  }
  assert {
    condition     = toset(aws_cognito_user_pool_client.mobile["admin-ios"].supported_identity_providers) == toset(["Google", "SignInWithApple"]) && toset(aws_cognito_user_pool_client.mobile["ios"].supported_identity_providers) == toset(["Google", "SignInWithApple"]) && toset(aws_cognito_user_pool_client.mobile["android"].supported_identity_providers) == toset(["Google"])
    error_message = "Apple sign-in belongs only on iOS."
  }
  assert {
    condition     = alltrue([for platform, client in aws_cognito_user_pool_client.mobile : !client.generate_secret && client.allowed_oauth_flows == toset(["code"]) && client.callback_urls == toset([platform == "delivery-ios" ? "homechef-delivery:/auth/callback" : platform == "admin-ios" ? "homechef-admin:/auth/callback" : platform == "vendor-ios" ? "homechef-vendor:/auth/callback" : "homechef-customer:/auth/callback"])])
    error_message = "Only public Fe3dr code clients may be used."
  }
}

run "production_runtime" {
  assert {
    condition     = length(aws_appautoscaling_target.api) == 0 && length(aws_appautoscaling_policy.api) == 0 && length(aws_ecs_service.coordination) == 0
    error_message = "No scaling or coordination service before database initialization."
  }
  assert {
    condition     = !strcontains(aws_iam_role_policy.storage.policy, "s3:ListBucket") && !strcontains(aws_iam_role_policy.storage.policy, "838547582458/*") && strcontains(aws_iam_role_policy.storage.policy, "documents-838547582458/orders/*") && strcontains(aws_iam_role_policy.storage.policy, "assets-838547582458/customers/*/avatar/*")
    error_message = "Limit the runtime to known media folders without bucket listing."
  }
  override_resource {
    target          = aws_cognito_user_pool_client.browser
    values          = { id = "browser" }
    override_during = plan
  }
  override_resource {
    target          = aws_cognito_user_pool_client.mobile
    values          = { id = "fixture" }
    override_during = plan
  }
  variables { database_ready = false }
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  command = plan
  assert {
    condition     = toset(jsondecode(local.app_config).mobilePoolAllowlist) == toset(["customer", "business", "internal", "delivery"]) && one([for app in jsondecode(local.app_config).products[0].apps : app.allowedEmailsEnv if app.authContext == "internal"]) == "HOMECHEF_ADMIN_ALLOWED_EMAILS"
    error_message = "Mobile admin must use the internal pool and server allowlist."
  }
  assert {
    condition     = aws_ecs_task_definition.application.family == "fe3dr-production" && aws_ecs_task_definition.application.runtime_platform[0].cpu_architecture == "ARM64" && aws_ecs_task_definition.application.network_mode == "awsvpc"
    error_message = "Use the production ARM64 task."
  }
  assert {
    condition     = length(aws_ecs_service.application) == 0 && alltrue([for bucket in aws_s3_bucket_public_access_block.files : bucket.block_public_policy && bucket.restrict_public_buckets])
    error_message = "Never start before database initialization or expose stored documents."
  }
}

run "private_service_after_initialization" {
  command = plan
  variables {
    initialize_database = true
    database_ready      = true
  }
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  override_data {
    target = data.aws_ssm_parameter.subnets
    values = { value = "subnet-11111111111111111,subnet-22222222222222222" }
  }
  override_data {
    target = data.aws_ssm_parameter.database_client
    values = { value = "sg-11111111111111111" }
  }
  assert {
    condition = (
      aws_ecs_task_definition.application.cpu == "256" &&
      aws_ecs_task_definition.application.memory == "1024" &&
      aws_ecs_service.application[0].desired_count == 1 &&
      aws_ecs_service.application[0].deployment_minimum_healthy_percent == 100 &&
      aws_ecs_service.application[0].deployment_circuit_breaker[0].rollback &&
      aws_appautoscaling_target.api[0].min_capacity == 1 &&
      aws_appautoscaling_target.api[0].max_capacity == 3 &&
      length(aws_appautoscaling_policy.api) == 2 &&
      alltrue([for p in aws_appautoscaling_policy.api : (
        p.target_tracking_scaling_policy_configuration[0].scale_in_cooldown >= 300 &&
        p.target_tracking_scaling_policy_configuration[0].scale_out_cooldown <= 60 &&
        !p.target_tracking_scaling_policy_configuration[0].disable_scale_in
      )])
    )
    error_message = "Keep one warm API, bounded scale-out, gradual scale-in and rolling recovery."
  }
  assert {
    condition = (
      aws_ecs_service.coordination[0].desired_count == 1 &&
      !aws_ecs_service.coordination[0].network_configuration[0].assign_public_ip &&
      length(aws_ecs_service.coordination[0].load_balancer) == 0 &&
      aws_ecs_service.coordination[0].deployment_maximum_percent == 100 &&
      length(aws_vpc_security_group_ingress_rule.coordination) == 2 &&
      length(aws_ecs_service.coordination[0].service_registries) == 1
    )
    error_message = "Replicas must share one private coordination service without a public endpoint."
  }
  assert {
    condition     = length(aws_ecs_service.application) == 1 && !aws_ecs_service.application[0].network_configuration[0].assign_public_ip
    error_message = "The initialized service must stay private."
  }
}

run "public_edge" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition     = aws_lb_listener.https.protocol == "HTTPS" && aws_lb_listener.https.default_action[0].type == "fixed-response" && aws_lb.edge.drop_invalid_header_fields
    error_message = "Reject unmatched requests and require HTTPS."
  }
}

run "keep_cloudflare_proxy" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition     = length(cloudflare_dns_record.origin) == 5 && alltrue([for record in cloudflare_dns_record.origin : record.proxied && record.type == "CNAME" && contains(setunion(toset(local.edge_hosts), local.portal_names), record.name)])
    error_message = "Only the five production aliases can point at the load balancer."
  }
}


run "branded_login" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition     = aws_acm_certificate.login.domain_name == "login.fe3dr.com" && aws_acm_certificate.login.region == "us-east-1" && aws_cognito_user_pool_client.mobile["vendor-ios"].callback_urls == toset(["homechef-vendor:/auth/callback"])
    error_message = "Login needs a CloudFront certificate and a separate vendor callback."
  }
}

run "web_access" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition = length(aws_cognito_user_pool_client.browser) == 3 && alltrue([for host, client in aws_cognito_user_pool_client.browser :
    !client.generate_secret && client.callback_urls == toset(["https://${host}/bff/auth/callback"]) && client.supported_identity_providers == toset(["Google"])])
    error_message = "Isolate Google-only browser clients with exact HTTPS callbacks."
  }
}

run "serverless_web" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition     = alltrue([for host in keys(local.sites) : cloudflare_dns_record.origin[host].content == "d1rptvmfjf9to0.cloudfront.net"]) && aws_ecs_task_definition.application.cpu == "256" && aws_ecs_task_definition.application.memory == "1024"
    error_message = "Use CloudFront for portals and a bounded backend task."
  }
}

run "transactional_mail" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition     = aws_sesv2_email_identity.mail.email_identity == "fe3dr.com" && length(cloudflare_dns_record.dkim) == 3 && alltrue([for record in cloudflare_dns_record.dkim : !record.proxied && endswith(record.content, ".dkim.amazonses.com")])
    error_message = "Use Fe3dr's own SES identity and three unproxied DKIM records."
  }
}

run "isolated_ocr" {
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  command = plan
  variables {
    ocr_image = "838547582458.dkr.ecr.ap-south-1.amazonaws.com/roamie-production-api@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  }
  assert {
    condition     = aws_lambda_function.ocr.timeout == 12 && length(aws_lambda_function.ocr.environment) == 0 && aws_lambda_function.ocr.function_name == "fe3dr-production-document-ocr"
    error_message = "Fe3dr must use a dedicated worker without a result cache."
  }
}

run "ocr_runtime_permissions" {
  command = plan
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  override_resource {
    target          = aws_cloudwatch_log_group.ocr
    values          = { arn = "arn:aws:logs:ap-south-1:838547582458:log-group:/fe3dr/production/document-ocr" }
    override_during = plan
  }
  override_resource {
    target          = aws_lambda_function.ocr
    values          = { arn = "arn:aws:lambda:ap-south-1:838547582458:function:fe3dr-production-document-ocr" }
    override_during = plan
  }
  assert {
    condition = (
      aws_iam_role.ocr.name == "fe3dr-production-document-ocr" &&
      aws_iam_role.ocr.name != aws_iam_role.runtime.name &&
      jsondecode(aws_iam_role_policy.ocr.policy).Statement == [{
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "arn:aws:logs:ap-south-1:838547582458:log-group:/fe3dr/production/document-ocr:*"
      }] &&
      jsondecode(aws_iam_role_policy.invoke_ocr.policy).Statement == [{
        Effect = "Allow", Action = "lambda:InvokeFunction", Resource = "arn:aws:lambda:ap-south-1:838547582458:function:fe3dr-production-document-ocr"
      }]
    )
    error_message = "Only invoke the Fe3dr worker and grant it only its own log streams."
  }
}

run "stripe_test_slot" {
  command = plan
  variables {
    stripe_au_test_secret_arn = "arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/stripe-au-test-ABC123"
    stripe_vault_key_arn      = "arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/stripe-vault-DEF456"
  }
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  assert {
    condition     = length(local.stripe_vault_binding) == 1 && local.stripe_vault_binding[0].valueFrom == var.stripe_vault_key_arn && length(local.stripe_test_bindings) == 3 && alltrue([for s in local.stripe_test_bindings : startswith(s.name, "STRIPE_AU_TEST_") && startswith(s.valueFrom, var.stripe_au_test_secret_arn)])
    error_message = "The sandbox may only populate AU test secrets."
  }
  assert {
    condition     = aws_lb_listener_rule.stripe_webhook.priority == 26 && length(aws_lb_listener_rule.stripe_webhook.condition) == 3
    error_message = "Stripe requires explicit method, host and path conditions."
  }
}

run "production_docket_delivery" {
  command = plan
  variables {
    assisted_onboarding = true
  }
  override_data {
    target = data.aws_ssm_parameter.endpoint
    values = { value = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" }
  }
  override_data {
    target = data.aws_cloudformation_stack.docket[0]
    values = {
      outputs = {
        StartUrl = "https://sqs.ap-south-1.amazonaws.com/838547582458/fe3dr-production-docket-start"
        WorkUrl  = "https://sqs.ap-south-1.amazonaws.com/838547582458/fe3dr-production-docket-work"
      }
    }
  }
  assert {
    condition     = local.docket_environment.DOCKET_START_QUEUE != local.docket_environment.DOCKET_WORK_QUEUE && local.docket_environment.DOCKET_SCHEMA_RELEASE == "20261227000001"
    error_message = "Production requires separate delivery queues and schema verification."
  }
}
