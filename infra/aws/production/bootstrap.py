"""One-time Fe3dr setup over the verified prod-nat SSM tunnel. Never rotate a credential."""

import base64
import json
import os
from pathlib import Path
import secrets
import subprocess
import uuid
import tempfile
from contextlib import ExitStack

ROOT = Path(__file__).resolve().parent
SECRET = "/fe3dr/production/runtime"
HOST = "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com"


def aws(*args, payload=None):
    command = [
        "aws",
        "--profile",
        "tesserix-production-ops",
        "--region",
        "ap-south-1",
        *args,
        "--output",
        "json",
    ]
    with ExitStack() as stack:
        if payload:
            handle = stack.enter_context(
                tempfile.NamedTemporaryFile(mode="w", suffix=".json")
            )
            json.dump(payload, handle)
            handle.flush()
            command.extend(["--cli-input-json", "file://" + handle.name])
        result = subprocess.run(command, text=True, capture_output=True)
    if result.returncode:
        raise SystemExit("AWS operation failed: " + args[1])
    return json.loads(result.stdout)


def sql(username, password, database, query):
    env = dict(
        os.environ,
        PGHOST=HOST,
        PGHOSTADDR="127.0.0.1",
        PGPORT="25483",
        PGDATABASE=database,
        PGUSER=username,
        PGPASSWORD=password,
        PGCONNECT_TIMEOUT="30",
        PGSSLMODE="verify-full",
        PGSSLROOTCERT=str(ROOT.parent / "certs/rds-global-bundle.pem"),
    )
    result = subprocess.run(
        ["psql", "-XAtqw", "-v", "ON_ERROR_STOP=1"],
        input=query,
        text=True,
        capture_output=True,
        env=env,
    )
    if result.returncode:
        raise SystemExit(
            "PostgreSQL operation failed. Inspect metadata before retrying."
        )
    return result.stdout.strip()


def main():
    if aws("sts", "get-caller-identity")["Account"] != "838547582458":
        raise SystemExit("Unexpected account")
    instance = aws(
        "rds", "describe-db-instances", "--db-instance-identifier", "prod-postgres"
    )["DBInstances"][0]
    if (
        instance["Endpoint"]["Address"] != HOST
        or not instance["DeletionProtection"]
        or instance["DBInstanceStatus"] != "available"
    ):
        raise SystemExit("Unexpected production instance")
    if aws("secretsmanager", "describe-secret", "--secret-id", SECRET).get(
        "VersionIdsToStages"
    ):
        raise SystemExit("Runtime secret already initialized")
    admin = json.loads(
        aws(
            "secretsmanager",
            "get-secret-value",
            "--secret-id",
            instance["MasterUserSecret"]["SecretArn"],
        )["SecretString"]
    )

    def execute(query):
        return sql(database="postgres", username=admin["username"], password=admin["password"], query=query)

    if (
        execute(
            "SELECT NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='fe3dr_app') AND NOT EXISTS (SELECT 1 FROM pg_database WHERE datname='fe3dr_production');"
        )
        != "t"
    ):
        raise SystemExit("Refusing pre-existing role or database")
    password = secrets.token_urlsafe(48)

    def key():
        return base64.b64encode(secrets.token_bytes(32)).decode()

    aws(
        "secretsmanager",
        "put-secret-value",
        payload={
            "SecretId": SECRET,
            "ClientRequestToken": str(
                uuid.uuid5(uuid.NAMESPACE_URL, "fe3dr-production-runtime-v1")
            ),
            "SecretString": json.dumps(
                dict(
                    db_password=password, bff_hmac_key=key(), session_encrypt_key=key()
                )
            ),
        },
    )
    execute((ROOT / "bootstrap.sql").read_text())
    execute(
        "SET password_encryption TO 'scram-sha-256'; ALTER ROLE fe3dr_app LOGIN PASSWORD '"
        + password
        + "';"
    )
    if (
        sql(
            "fe3dr_app",
            password,
            "fe3dr_production",
            "SELECT current_user, current_database(),ssl FROM pg_stat_ssl WHERE pid=pg_backend_pid();",
        )
        != "fe3dr_app|fe3dr_production|t"
    ):
        raise SystemExit("Database connection verification failed")
    print("Verified isolated Fe3dr role, database and TLS session.")


if __name__ == "__main__":
    main()
