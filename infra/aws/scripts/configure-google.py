#!/usr/bin/env python3
"""Configure a dedicated Cognito Google provider without putting credentials in state."""

import argparse
import json
import pathlib
import subprocess
import tempfile

ACCOUNT = "737498657979"
REGION = "ap-south-1"
CALLBACK = f"https://homechef-development-{ACCOUNT}.auth.{REGION}.amazoncognito.com/oauth2/idpresponse"


def aws(*args, payload=None):
    command = ["aws", "--region", REGION, *args]
    with tempfile.TemporaryDirectory(prefix="homechef-google-") as directory:
        if payload is not None:
            file = pathlib.Path(directory) / "input.json"
            file.write_text(json.dumps(payload))
            file.chmod(0o600)
            command += ["--cli-input-json", "file://" + str(file)]
        result = subprocess.run(command, capture_output=True)
    if result.returncode:
        # AWS errors can echo submitted fields; never print them here.
        raise RuntimeError(
            f"AWS operation {args[0]} {args[1]} failed; inspect account permissions and resource metadata"
        )
    return json.loads(result.stdout) if result.stdout.strip() else {}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--pool", required=True)
    parser.add_argument("--secret", required=True)
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    if aws("sts", "get-caller-identity")["Account"] != ACCOUNT:
        raise SystemExit(
            "Refusing to configure Google outside the verified development account"
        )
    if (
        not args.pool.startswith(REGION + "_")
        or f":{REGION}:{ACCOUNT}:secret:/homechef/development/google-oauth-"
        not in args.secret
    ):
        raise SystemExit("Unexpected development pool or secret reference")
    secret = aws(
        "secretsmanager",
        "get-secret-value",
        "--secret-id",
        args.secret,
        "--version-id",
        args.version,
    )
    credential = json.loads(secret["SecretString"])
    if credential.get("project_id") != "tesseracthub-480811" or credential.get(
        "redirect_uris"
    ) != [CALLBACK]:
        raise SystemExit(
            "Google credential does not match the dedicated development project and callback"
        )
    details = {
        "client_id": credential["client_id"],
        "client_secret": credential["client_secret"],
        "authorize_scopes": "openid email profile",
    }
    providers = aws(
        "cognito-idp", "list-identity-providers", "--user-pool-id", args.pool
    ).get("Providers", [])
    exists = any(item["ProviderName"] == "Google" for item in providers)
    payload = {
        "UserPoolId": args.pool,
        "ProviderName": "Google",
        "ProviderDetails": details,
        "AttributeMapping": {
            "email": "email",
            "email_verified": "email_verified",
            "name": "name",
            "picture": "picture",
        },
    }
    if not exists:
        payload["ProviderType"] = "Google"
    aws(
        "cognito-idp",
        "update-identity-provider" if exists else "create-identity-provider",
        payload=payload,
    )
    print(
        f"Configured Google identity provider for development pool {args.pool}; credential values were not printed"
    )


if __name__ == "__main__":
    main()
