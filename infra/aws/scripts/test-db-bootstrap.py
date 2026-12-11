#!/usr/bin/env python3
"""Run database bootstrap tests against an owned, disposable local PG17 fixture."""

import json
import os
import pathlib
import secrets
import subprocess
import time
import urllib.parse
import uuid

root = pathlib.Path(__file__).resolve().parents[3]
docker = ["docker", "--context", "colima-homechef-development"]
name = "homechef-bootstrap-test-" + uuid.uuid4().hex[:8]
env = os.environ.copy()
password = secrets.token_urlsafe(32)
env["POSTGRES_PASSWORD"] = password
result = subprocess.run(
    [
        *docker,
        "run",
        "--rm",
        "-d",
        "--name",
        name,
        "-e",
        "POSTGRES_PASSWORD",
        "-p",
        "127.0.0.1::5432",
        "postgres:17-alpine",
    ],
    env=env,
    capture_output=True,
)
if result.returncode:
    raise SystemExit("Could not start the disposable local fixture")
try:
    for _ in range(60):
        if (
            subprocess.run(
                [*docker, "exec", name, "pg_isready", "-U", "postgres"],
                capture_output=True,
            ).returncode
            == 0
        ):
            break
        time.sleep(0.5)
    else:
        raise SystemExit("PostgreSQL fixture did not become ready")
    port = json.loads(subprocess.check_output([*docker, "inspect", name]))[0][
        "NetworkSettings"
    ]["Ports"]["5432/tcp"][0]["HostPort"]
    env["HOMECHEF_BOOTSTRAP_TEST_DSN"] = (
        f"postgres://postgres:{urllib.parse.quote(password)}@127.0.0.1:{port}/postgres?sslmode=disable"
    )
    result = subprocess.run(
        ["go", "test", "-race", "./internal/devbootstrap", "-count=1", "-v"],
        cwd=root / "apps/api",
        env=env,
    )
finally:
    subprocess.run([*docker, "stop", name], capture_output=True)
raise SystemExit(result.returncode)
