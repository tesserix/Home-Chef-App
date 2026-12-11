#!/usr/bin/env python3
"""Initialize the dedicated runtime secret once; never rotate an existing version."""

import base64
import json
import os
import secrets
import subprocess
import tempfile
import uuid

AWS = ["aws", "--profile", "tesserix-development", "--region", "ap-south-1"]


def read(*args):
    result = subprocess.run([*AWS, *args], capture_output=True, text=True)
    if result.returncode:
        raise SystemExit("AWS runtime-secret operation failed; no credentials printed")
    return json.loads(result.stdout)


if read("sts", "get-caller-identity")["Account"] != "737498657979":
    raise SystemExit("Refusing unexpected AWS account")
name = "/homechef/development/runtime"
metadata = read("secretsmanager", "describe-secret", "--secret-id", name)
if metadata.get("VersionIdsToStages"):
    print("Runtime secret already initialized; left unchanged")
else:
    payload = {
        "SecretId": name,
        "ClientRequestToken": str(
            uuid.uuid5(
                uuid.NAMESPACE_URL, "homechef-development-runtime-initial-version"
            )
        ),
        "SecretString": json.dumps(
            {
                "db_password": secrets.token_urlsafe(48),
                "bff_hmac_key": base64.b64encode(secrets.token_bytes(32)).decode(),
                "session_encrypt_key": base64.b64encode(
                    secrets.token_bytes(32)
                ).decode(),
            }
        ),
    }
    with tempfile.NamedTemporaryFile(
        mode="w", prefix="homechef-runtime-", suffix=".json"
    ) as file:
        os.chmod(file.name, 0o600)
        json.dump(payload, file)
        file.flush()
        read(
            "secretsmanager",
            "put-secret-value",
            "--cli-input-json",
            "file://" + file.name,
        )
    print(
        "Initialized dedicated HomeChef runtime secret; no existing credential rotated"
    )
