# Isolate Valkey and JetStream from API task churn. Only the application
# tasks have the client group. No load balancer, public IP or task IAM role.
locals {
  coordination_host  = "state.fe3dr.internal"
  coordination_ports = var.database_ready ? { cache = 6379, events = 4222 } : {}
}
resource "aws_service_discovery_private_dns_namespace" "internal" {
  count = var.database_ready ? 1 : 0
  name  = "fe3dr.internal"
  vpc   = aws_security_group.egress.vpc_id
}

resource "aws_service_discovery_service" "coordination" {
  count = var.database_ready ? 1 : 0
  name  = "state"
  dns_config {
    namespace_id   = aws_service_discovery_private_dns_namespace.internal[0].id
    routing_policy = "MULTIVALUE"
    dns_records {
      ttl  = 10
      type = "A"
    }
  }
}

resource "aws_security_group" "coordination" {
  count       = var.database_ready ? 1 : 0
  name        = "${local.name}-coordination"
  description = "Private Valkey and NATS for Fe3dr API tasks"
  vpc_id      = aws_security_group.egress.vpc_id
  egress {
    protocol    = "tcp"
    from_port   = 443
    to_port     = 443
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_security_group" "coordination_client" {
  count       = var.database_ready ? 1 : 0
  name        = "${local.name}-coordination-client"
  description = "Access from Fe3dr API to private coordination service"
  vpc_id      = aws_security_group.egress.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "coordination" {
  for_each                     = local.coordination_ports
  security_group_id            = aws_security_group.coordination[0].id
  referenced_security_group_id = aws_security_group.coordination_client[0].id
  ip_protocol                  = "tcp"
  from_port                    = each.value
  to_port                      = each.value
}
resource "aws_vpc_security_group_egress_rule" "coordination" {
  for_each                     = local.coordination_ports
  security_group_id            = aws_security_group.coordination_client[0].id
  referenced_security_group_id = aws_security_group.coordination[0].id
  ip_protocol                  = "tcp"
  from_port                    = each.value
  to_port                      = each.value
}

resource "aws_ecs_task_definition" "coordination" {
  count                    = var.database_ready ? 1 : 0
  family                   = "${local.name}-coordination"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "256"
  memory                   = "512"
  skip_destroy             = true
  execution_role_arn       = aws_iam_role.execution.arn
  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
  container_definitions = jsonencode([
    {
      name         = "cache", image = "valkey/valkey:9-alpine@sha256:ae04a5023e8dcdcf6aee74542ca38e1e55769bad888e7b2fb99c232b6a63b21a", essential = true, memoryReservation = 160,
      command      = ["valkey-server", "--maxmemory", "128mb", "--maxmemory-policy", "allkeys-lru", "--save", "", "--appendonly", "no"],
      healthCheck  = { command = ["CMD-SHELL", "valkey-cli ping | grep -q PONG"], interval = 15, timeout = 5, retries = 3, startPeriod = 30 },
      portMappings = [{ containerPort = 6379 }], logConfiguration = local.log_configuration
    },
    {
      name         = "events", image = "nats:2-alpine@sha256:558394a23dd3c36f2d3a64b51865fd09908010e80a542cea5e75c2af543ed62a", essential = true, memoryReservation = 128,
      command      = ["-js", "-m", "8222", "--store_dir", "/tmp/nats"],
      healthCheck  = { command = ["CMD-SHELL", "wget -q -O /dev/null http://127.0.0.1:8222/healthz"], interval = 15, timeout = 5, retries = 3, startPeriod = 30 },
      portMappings = [{ containerPort = 4222 }], logConfiguration = local.log_configuration
    }
  ])
}

resource "aws_ecs_service" "coordination" {
  count                 = var.database_ready ? 1 : 0
  name                  = "${local.name}-coordination"
  cluster               = aws_ecs_cluster.application.id
  task_definition       = aws_ecs_task_definition.coordination[0].arn
  launch_type           = "FARGATE"
  desired_count         = 1
  wait_for_steady_state = true
  # Never advertise two independent servers during a replacement.
  deployment_minimum_healthy_percent = 0
  deployment_maximum_percent         = 100
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }
  service_registries {
    registry_arn = aws_service_discovery_service.coordination[0].arn
  }
  network_configuration {
    subnets          = split(",", data.aws_ssm_parameter.subnets.value)
    security_groups  = [aws_security_group.coordination[0].id]
    assign_public_ip = false
  }
  depends_on = [aws_vpc_security_group_ingress_rule.coordination, aws_vpc_security_group_egress_rule.coordination]
  lifecycle { prevent_destroy = true }
}
