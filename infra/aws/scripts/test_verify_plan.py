import importlib.util
import pathlib
import unittest

spec = importlib.util.spec_from_file_location(
    "verify_plan", pathlib.Path(__file__).with_name("verify-plan.py")
)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


def plan(resource, after, actions=None):
    return {
        "resource_changes": [
            {
                "address": "homechef.test",
                "type": resource,
                "change": {"actions": actions or ["create"], "after": after},
            }
        ]
    }


class PlanPolicyTests(unittest.TestCase):
    def test_rejects_replacement_even_for_own_product(self):
        with self.assertRaisesRegex(ValueError, "separate explicit approval"):
            module.verify_plan(plan("aws_ecs_service", {}, ["delete", "create"]))

    def test_rejects_product_owned_replacement_rds_and_shared_vpc(self):
        for resource in ["aws_db_instance", "aws_vpc", "aws_nat_gateway"]:
            with self.assertRaisesRegex(ValueError, "shared RDS/VPC/NAT"):
                module.verify_plan(plan(resource, {}))

    def test_rejects_unauthenticated_forwarding(self):
        with self.assertRaisesRegex(ValueError, "Cognito authentication"):
            module.verify_plan(
                plan(
                    "aws_lb_listener",
                    {"protocol": "HTTPS", "default_action": [{"type": "forward"}]},
                )
            )

    def test_rejects_public_tasks_and_early_start(self):
        with self.assertRaises(ValueError):
            module.verify_plan(
                plan(
                    "aws_ecs_service",
                    {
                        "desired_count": 1,
                        "network_configuration": [{"assign_public_ip": True}],
                    },
                )
            )

    def test_rejects_dst_dependent_shutdown(self):
        with self.assertRaisesRegex(ValueError, "fixed midnight AEST"):
            module.verify_plan(
                plan(
                    "aws_scheduler_schedule",
                    {
                        "schedule_expression": "cron(0 0 * * ? *)",
                        "schedule_expression_timezone": "Australia/Melbourne",
                    },
                )
            )

    def test_accepts_private_stopped_service(self):
        self.assertEqual(
            module.verify_plan(
                plan(
                    "aws_ecs_service",
                    {
                        "desired_count": 0,
                        "network_configuration": [{"assign_public_ip": False}],
                    },
                )
            )["create"],
            1,
        )


if __name__ == "__main__":
    unittest.main()


def retained_revision():
    family = "homechef-development"
    result = plan(
        "aws_ecs_task_definition",
        {"family": family, "skip_destroy": True},
        ["create", "delete"],
    )
    result["resource_changes"][0]["change"]["before"] = {
        "family": family,
        "skip_destroy": True,
        "arn": "arn:aws:ecs:ap-south-1:737498657979:task-definition/" + family + ":1",
    }
    return result


class RetainedRevisionTests(unittest.TestCase):
    def test_accepts_new_revision_when_old_revision_is_retained(self):
        summary = module.verify_plan(retained_revision())
        self.assertEqual(summary["delete"], 0)
        self.assertEqual(summary["create"], 1)
        self.assertEqual(summary["retained_revisions"], 1)

    def test_rejects_revision_without_prior_retention_or_changed_family(self):
        for field, value in [("skip_destroy", False), ("family", "another-product")]:
            result = retained_revision()
            result["resource_changes"][0]["change"]["before"][field] = value
            with self.assertRaises(ValueError):
                module.verify_plan(result)
