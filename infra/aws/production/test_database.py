import os
import secrets
import subprocess
import time
import unittest
import uuid
from pathlib import Path


class DatabaseTest(unittest.TestCase):
    def test_isolated_database(self):
        name = "fe3dr-test-" + uuid.uuid4().hex[:10]
        env = dict(os.environ, POSTGRES_PASSWORD=secrets.token_urlsafe(40))
        subprocess.run(
            [
                "docker",
                "run",
                "-d",
                "--rm",
                "--name",
                name,
                "-e",
                "POSTGRES_PASSWORD",
                "postgres:17-alpine",
            ],
            env=env,
            check=True,
            stdout=subprocess.DEVNULL,
        )
        self.addCleanup(
            subprocess.run, ["docker", "stop", name], stdout=subprocess.DEVNULL
        )

        def sql(command):
            return subprocess.run(
                [
                    "docker",
                    "exec",
                    "-i",
                    name,
                    "psql",
                    "-XAtq",
                    "-v",
                    "ON_ERROR_STOP=1",
                    "-U",
                    "postgres",
                ],
                input=command,
                capture_output=True,
                text=True,
            )

        for _ in range(90):
            if sql("SELECT 1;").stdout.strip() == "1":
                break
            time.sleep(0.5)
        setup = Path(__file__).with_name("bootstrap.sql").read_text()
        self.assertEqual(sql(setup).returncode, 0)
        self.assertEqual(sql(setup).returncode, 0)
        self.assertEqual(
            sql(
                "SELECT rolconnlimit, rolcanlogin, rolsuper, rolcreatedb, rolcreaterole FROM pg_roles WHERE rolname='fe3dr_app';"
            ).stdout.strip(),
            "6|f|f|f|f",
        )
        self.assertEqual(
            sql(
                "SELECT pg_get_userbyid(datdba),has_database_privilege('public',datname,'CONNECT') FROM pg_database WHERE datname='fe3dr_production';"
            ).stdout.strip(),
            "fe3dr_app|f",
        )
