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
