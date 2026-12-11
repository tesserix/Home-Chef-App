#!/usr/bin/env python3
"""Smoke-test the built edge image with real HTTP requests in an owned fixture."""

import argparse
import json
import subprocess
import time
import urllib.error
import urllib.request
import uuid

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--tag", default="local-validation")
args = parser.parse_args()
docker = ["docker", "--context", "colima-homechef-development"]
name = "homechef-edge-test-" + uuid.uuid4().hex[:8]
subprocess.run(
    [
        *docker,
        "run",
        "--rm",
        "-d",
        "--name",
        name,
        "-p",
        "127.0.0.1::8080",
        f"homechef-development/edge:{args.tag}",
    ],
    capture_output=True,
    check=True,
)
try:
    port = json.loads(subprocess.check_output([*docker, "inspect", name]))[0][
        "NetworkSettings"
    ]["Ports"]["8080/tcp"][0]["HostPort"]

    def request(host, path):
        req = urllib.request.Request(
            f"http://127.0.0.1:{port}{path}", headers={"Host": host}
        )
        return urllib.request.urlopen(req, timeout=3)

    for attempt in range(30):
        try:
            with request("homechef-dev.tesserix.app", "/") as response:
                assert response.status == 200
            break
        except (OSError, urllib.error.URLError):
            if attempt == 29:
                raise
            time.sleep(0.2)
    for host, path in [
        ("homechef-dev.tesserix.app", "/login"),
        ("app.homechef-dev.tesserix.app", "/"),
        ("admin.homechef-dev.tesserix.app", "/"),
        ("vendors.homechef-dev.tesserix.app", "/"),
        ("delivery.homechef-dev.tesserix.app", "/"),
        ("api.homechef-dev.tesserix.app", "/docs/"),
        ("api.homechef-dev.tesserix.app", "/docs/swagger-ui-bundle.js"),
        ("api.homechef-dev.tesserix.app", "/docs/openapi.json"),
    ]:
        with request(host, path) as response:
            assert response.status == 200, (host, path, response.status)
            assert response.headers["X-Content-Type-Options"] == "nosniff"
            assert response.read(100), (host, path, "empty body")
    for path in ["/internal/auth/upsert-user", "/metrics"]:
        try:
            request("api.homechef-dev.tesserix.app", path)
            raise AssertionError("Internal endpoint reached the API")
        except urllib.error.HTTPError as error:
            assert error.code == 404
    with request(
        "app.homechef-dev.tesserix.app", "/?code=private-test-code"
    ) as response:
        response.read()
    logs = subprocess.check_output([*docker, "logs", name], stderr=subprocess.STDOUT)
    assert b"private-test-code" not in logs, "Query secret appeared in edge logs"
    print(
        "Edge smoke test passed: all frontends, docs/assets, internal refusal and query redaction"
    )
finally:
    subprocess.run([*docker, "stop", name], capture_output=True, check=True)
