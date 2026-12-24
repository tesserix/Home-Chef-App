"""Initialize the empty Fe3dr secret once. Never export or rotate credentials."""
import json
import os
import secrets
import subprocess
import tempfile


def aws(profile, *args, payload=None):
    command = ["aws", "--profile", profile, "--region", "ap-south-1", *args, "--output", "json"]
    with tempfile.NamedTemporaryFile("w",suffix=".json") as handle:
        if payload:
            json.dump(payload,handle)
            handle.flush()
            command.extend(["--cli-input-json", "file://"+handle.name])
        result = subprocess.run(command, capture_output=True, text=True)
    if result.returncode:
        raise SystemExit("AWS operation failed: " + args[1])
    return json.loads(result.stdout)


def main():
    platform = os.environ["FE3DR_PLATFORM_PROFILE"]
    prod = "tesserix-production-ops"
    for profile, account in ((platform, "916521377677"), (prod, "838547582458")):
        if aws(profile, "sts", "get-caller-identity")["Account"] != account:
            raise SystemExit("Unexpected account")
    target = "/fe3dr/production/chef-agent"
    meta = aws(prod, "secretsmanager", "describe-secret", "--secret-id", target)
    if meta.get("VersionIdsToStages"):
        raise SystemExit("Already initialized. Refusing to replace the secret.")
    stack = aws(platform, "cloudformation", "describe-stack-resource", "--stack-name",
                "tesserix-fe3dr-menu-client", "--logical-resource-id", "Client")
    client_id = stack["StackResourceDetail"]["PhysicalResourceId"]
    client = aws(platform, "cognito-idp", "describe-user-pool-client", "--user-pool-id",
                 "ap-south-1_aOLumCLlG", "--client-id", client_id)["UserPoolClient"]
    if (client["ClientName"] != "fe3dr-menu-production" or
            client["AllowedOAuthFlows"] != ["client_credentials"] or
            client["AllowedOAuthScopes"] != ["agentgateway/invoke"]):
        raise SystemExit("Unexpected client")
    value = {"client_id": client_id, "client_secret": client["ClientSecret"], "token": secrets.token_urlsafe(48)}
    aws(prod, "secretsmanager", "put-secret-value",
        payload={"SecretId": target, "SecretString": json.dumps(value)})
    print("Initialized Fe3dr workload credential")


if __name__ == "__main__":
    main()
