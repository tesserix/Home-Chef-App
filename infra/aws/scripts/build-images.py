#!/usr/bin/env python3
"""Build HomeChef development images without copying registry credentials into layers."""

import argparse
import pathlib
import subprocess

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--tag", required=True)
parser.add_argument("--context", default="colima-homechef-development")
args = parser.parse_args()
root = pathlib.Path(__file__).resolve().parents[3]
for image in ["api", "auth-bff", "database-bootstrap", "edge"]:
    command = [
        "docker",
        "--context",
        args.context,
        "build",
        "--platform",
        "linux/arm64",
        "-f",
        f"infra/aws/Dockerfile.{image}",
        "-t",
        f"homechef-development/{image}:{args.tag}",
    ]
    if image == "edge":
        command += ["--secret", f"id=npmrc,src={pathlib.Path.home() / '.npmrc'}"]
    subprocess.run([*command, "."], cwd=root, check=True)
