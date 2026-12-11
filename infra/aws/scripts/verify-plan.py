#!/usr/bin/env python3
"""Reject destructive, shared-foundation, or unauthenticated development plans."""

import argparse
import json


def verify_plan(plan):
    changes = [
        item
        for item in plan.get("resource_changes", [])
        if item.get("mode", "managed") == "managed"
    ]
    problems = []
    for item in changes:
        change = item["change"]
        actions = change["actions"]
        resource = item["type"]
        after = change.get("after") or {}
        if "delete" in actions:
            problems.append(
                f"{item['address']}: deletion or replacement needs separate explicit approval"
            )
        if resource in {
            "aws_db_instance",
            "aws_vpc",
            "aws_nat_gateway",
            "aws_internet_gateway",
        } and actions != ["no-op"]:
            problems.append(
                f"{item['address']}: shared RDS/VPC/NAT must not be created or mutated by this product plan"
            )
        if resource == "aws_subnet":
            if (
                after.get("vpc_id") != "vpc-0bdd0f13b1cb22fdd"
                or after.get("cidr_block") not in {"10.40.100.0/24", "10.40.101.0/24"}
                or after.get("map_public_ip_on_launch") is not False
            ):
                problems.append(
                    f"{item['address']}: unexpected or public runtime subnet"
                )
        if resource == "aws_ecs_service":
            for network in after.get("network_configuration", []):
                if network.get("assign_public_ip") is not False:
                    problems.append(
                        f"{item['address']}: task must not have a public IP"
                    )
            if "create" in actions and after.get("desired_count") != 0:
                problems.append(
                    f"{item['address']}: initial service must stay stopped until database approval and bootstrap"
                )
        if resource == "aws_lb_listener":
            if after.get("protocol") != "HTTPS":
                problems.append(f"{item['address']}: only HTTPS listeners are allowed")
            entries = after.get("default_action", [])
            if any(entry.get("type") == "forward" for entry in entries):
                auth = [
                    entry
                    for entry in entries
                    if entry.get("type") == "authenticate-cognito"
                ]
                if len(auth) != 1 or auth[0].get("order") != 1:
                    problems.append(
                        f"{item['address']}: forwarding must follow Cognito authentication"
                    )
                elif any(
                    config.get("on_unauthenticated_request") != "authenticate"
                    for config in auth[0].get("authenticate_cognito", [])
                ):
                    problems.append(
                        f"{item['address']}: anonymous forwarding is forbidden"
                    )
        if resource == "aws_s3_bucket_public_access_block":
            if not all(
                after.get(field) is True
                for field in [
                    "block_public_acls",
                    "block_public_policy",
                    "ignore_public_acls",
                    "restrict_public_buckets",
                ]
            ):
                problems.append(
                    f"{item['address']}: application buckets must remain private"
                )
        if resource == "aws_scheduler_schedule":
            if (
                after.get("schedule_expression") != "cron(0 14 * * ? *)"
                or after.get("schedule_expression_timezone") != "Etc/UTC"
            ):
                problems.append(
                    f"{item['address']}: shutdown must use fixed midnight AEST, not daylight-saving time"
                )
            if any(
                target.get("arn") != "arn:aws:scheduler:::aws-sdk:ecs:updateService"
                for target in after.get("target", [])
            ):
                problems.append(
                    f"{item['address']}: shutdown must target only the HomeChef ECS service"
                )
    if problems:
        raise ValueError("\n".join(problems))
    return {
        action: sum(action in item["change"]["actions"] for item in changes)
        for action in ["create", "update", "delete"]
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("plan_json")
    args = parser.parse_args()
    with open(args.plan_json) as file:
        result = verify_plan(json.load(file))
    print("Verified development plan:", json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    main()
