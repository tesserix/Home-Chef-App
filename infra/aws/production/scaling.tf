locals {
  api_min_tasks = 1
  api_max_tasks = 3
  scaling_metrics = {
    cpu    = { metric = "ECSServiceAverageCPUUtilization", target = 50 }
    memory = { metric = "ECSServiceAverageMemoryUtilization", target = 65 }
  }
}

# The API and its loopback auth proxy must scale as a unit. ECS emits both
# metrics even with zero requests, so quiet periods can still scale in.
resource "aws_appautoscaling_target" "api" {
  count              = var.database_ready ? 1 : 0
  min_capacity       = local.api_min_tasks
  max_capacity       = local.api_max_tasks
  resource_id        = "service/${aws_ecs_cluster.application.name}/${aws_ecs_service.application[0].name}"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"
}

# AWS expands on either signal and contracts only when both agree.
resource "aws_appautoscaling_policy" "api" {
  for_each           = var.database_ready ? local.scaling_metrics : {}
  name               = "${local.name}-${each.key}"
  policy_type        = "TargetTrackingScaling"
  resource_id        = aws_appautoscaling_target.api[0].resource_id
  scalable_dimension = aws_appautoscaling_target.api[0].scalable_dimension
  service_namespace  = aws_appautoscaling_target.api[0].service_namespace
  target_tracking_scaling_policy_configuration {
    target_value       = each.value.target
    scale_out_cooldown = 60
    scale_in_cooldown  = 300
    disable_scale_in   = false
    predefined_metric_specification {
      predefined_metric_type = each.value.metric
    }
  }
}
