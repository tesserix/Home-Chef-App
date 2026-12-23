"""Verify the HTTPS endpoint before routing either hostname to it."""

import json
import re
import subprocess
import sys

origin = sys.argv[1] if len(sys.argv) > 1 else None
if origin and not re.fullmatch(
    r"fe3dr-production-[0-9]+\.ap-south-1\.elb\.amazonaws\.com", origin
):
    raise SystemExit("Unexpected Fe3dr load balancer")
for host in ["fe3dr.com", "api.fe3dr.com"]:
    for path, expected in [
        ("/health/ready", 200),
        ("/api/v1/mobile/min-version?platform=ios&app=vendor", 200),
        ("/api/v1/mobile/min-version?platform=bad&app=vendor", 400),
        ("/api/v1/locations/countries", 200),
        ("/api/v1/chefs", 200),
        ("/auth/session", 401),
        ("/bff/api/v1/orders", 401),
        ("/internal/users/upsert", 404),
    ]:
        args = ["curl", "-sS", "--max-time", "15", "--write-out", "\\n%{http_code}"]
        if origin:
            args += ["--connect-to", f"{host}:443:{origin}:443"]
        res = subprocess.run(
            [*args, f"https://{host}{path}"], capture_output=True, text=True
        )
        if res.returncode:
            raise SystemExit(f"{host} transport failure {res.returncode}")
        body, status = res.stdout.rsplit("\n", 1)
        print(host, path, status)
        if int(status) != expected:
            raise SystemExit("Unexpected HTTP status")
        if expected != 404:
            payload = json.loads(body)
            if path.startswith("/api/v1/mobile/") and expected == 200:
                if payload.get("app") != "vendor" or payload.get("platform") != "ios" or not payload.get("minVersion"):
                    raise SystemExit("Incorrect mobile version result")
            if path == "/health/ready" and payload.get("ready") is not True:
                raise SystemExit("API unavailable")
            if path.startswith("/bff/") and payload.get("error") != "missing_session":
                raise SystemExit("Session proxy not reached")
