#!/usr/bin/env python3
"""Smoke-test the built edge image with real HTTP requests in an owned fixture."""

import argparse
import json
import re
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
            with request("dev.fe3dr.com", "/") as response:
                assert response.status == 200
            break
        except (OSError, urllib.error.URLError):
            if attempt == 29:
                raise
            time.sleep(0.2)
    for host, path in [
        ("dev.fe3dr.com", "/login"),
        ("app.dev.fe3dr.com", "/"),
        ("admin.dev.fe3dr.com", "/"),
        ("vendors.dev.fe3dr.com", "/"),
        ("delivery.dev.fe3dr.com", "/"),
        ("api.dev.fe3dr.com", "/docs/"),
        ("api.dev.fe3dr.com", "/docs/swagger-ui-bundle.js"),
        ("api.dev.fe3dr.com", "/docs/openapi.json"),
    ]:
        with request(host, path) as response:
            assert response.status == 200, (host, path, response.status)
            assert response.headers["X-Content-Type-Options"] == "nosniff"
            body = response.read()
            assert body, (host, path, "empty body")
            if path == "/login":
                assert b'id="root"' in body, "Customer login must load the customer SPA"
            if not host.startswith("api."):
                for asset in re.findall(rb'(?:src|href)="(/assets/[^" ]+)"', body):
                    with request(host, asset.decode()) as script:
                        assert script.status == 200, (host, asset)
                        assert b"<!DOCTYPE html" not in script.read(100), (
                            host,
                            asset,
                            "HTML served for bundle",
                        )
    for path in [
        "/d%6fcs/openapi.json",
        "/%64ocs/openapi.json",
        "/docs%2fopenapi.json",
        "//docs/openapi.json",
        "/x/../docs/openapi.json",
        "/internal/auth/upsert-user",
        "/metrics",
    ]:
        try:
            request("api.dev.fe3dr.com", path)
            raise AssertionError("Private or noncanonical endpoint was served")
        except urllib.error.HTTPError as error:
            assert error.code == 404
    with request("app.dev.fe3dr.com", "/?code=private-test-code") as response:
        response.read()
    logs = subprocess.check_output([*docker, "logs", name], stderr=subprocess.STDOUT)
    assert b"private-test-code" not in logs, "Query secret appeared in edge logs"
    print(
        "Edge smoke test passed: all frontends, docs/assets, internal refusal and query redaction"
    )
finally:
    subprocess.run([*docker, "stop", name], capture_output=True, check=True)
