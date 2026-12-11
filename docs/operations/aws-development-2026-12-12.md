# AWS development deployment record — 12 December 2026

## Provisioned and verified

HomeChef infrastructure is provisioned in AWS account `737498657979`,
`ap-south-1`, from PR #1260. It reuses shared VPC `vpc-0bdd0f13b1cb22fdd`,
RDS `development-shared-postgres` and the shared NAT. The dedicated private
subnets are `subnet-05c2c39259084bf0e` (`10.40.100.0/24`) and
`subnet-0166ea6a7dccba265` (`10.40.101.0/24`).

Terraform applied 83 creates, one imported OAuth-secret metadata update and no
resource deletions. The application ECS service has desired/running count zero.
The Google client supplied by the owner is in AWS Secrets Manager, pinned by
version identifier; no credential values entered source, plans or output.
The dedicated runtime secret was initialized once without rotating credentials.

Verified HTTPS/TLS and HTTP 302 to Cognito for all six public hosts:

- https://homechef-dev.tesserix.app/
- https://app.homechef-dev.tesserix.app/
- https://admin.homechef-dev.tesserix.app/
- https://vendors.homechef-dev.tesserix.app/
- https://delivery.homechef-dev.tesserix.app/
- https://api.homechef-dev.tesserix.app/docs/

Cognito Google attribute mapping includes verified email. Signup and token
refresh enforce the exact two-address allowlist. The ALB session cookie is
`HomeChefDevelopmentAccess`. WAF applies an IP rate limit before the ALB.

Read-only scheduler inspection confirmed `ENABLED`, `cron(0 14 * * ? *)`,
`Etc/UTC`, targeting only the HomeChef ECS service with desired count zero.
This is fixed midnight AEST, UTC+10, including during Melbourne daylight saving.
ALB/DNS/identity/storage remain provisioned; this is an application-compute
shutdown, not deletion of infrastructure or shutdown of shared services.

## Tested artifacts

Immutable ECR image tag: `016b42163f51454786e5933847eaa92a2412740d`.
All images were built locally for Linux ARM64 and published successfully:

| Repository under `homechef-development/` | Manifest digest |
|---|---|
| api | `sha256:242a40458c4386e6303606aa09d4ca74a78f8af89dd5d92e2a3f44f17ed198b3` |
| auth-bff | `sha256:f47de2dfce7314214f9be45e8ebbf2a2d7035a3238ae018cdcd6030747a9adc2` |
| database-bootstrap | `sha256:d7b46165a3eb55dacef740019738774565d065e029370b5ddd9064599d849fc4` |
| edge | `sha256:e62ad5563fcf109dcc59a7c0e1d849f0df920f15df30cf032c8411dfbee3380b` |

Commands actually run and passed:

- API and BFF: `go test -race ./...`, `go vet ./...`, `go build ./...`.
- `python3 infra/aws/scripts/test-db-bootstrap.py`: real disposable PG17,
  RDS-like non-superuser operator, retries, ownership/privileges, mismatched
  credentials and public ACL refusal.
- `node --test infra/aws/functions/access.test.mjs`: 11 access-policy tests.
- `pytest -q infra/aws/scripts/test_verify_plan.py`: six plan-policy tests.
- `ruff check infra/aws/scripts` and `ruff format --check infra/aws/scripts`.
- `terraform validate`, saved-plan inspection and `verify-plan.py` before apply.
- `build-images.py`; non-root `nginx -t`; `test-edge.py`: all frontend hosts,
  customer SPA fallback, local Swagger assets/OpenAPI, internal endpoint refusal,
  security headers and query-secret log redaction.
- Staged Gitleaks scans, no secrets found. The Secrets Manager version UUID was
  initially flagged heuristically; its variable was renamed to identify it as
  a version ID, and the scan passed without suppression.

## Approval still required before application startup

No live database bootstrap or API schema migration has been run. The owner must
approve creation of only `homechef_development` and `homechef_app` on the named
shared RDS instance, followed by initial HomeChef schema migrations. Startup
runs migrations automatically, so the service remains stopped until approval.
The registered task definitions initially use `not-deployed` image placeholders;
replace these with the tested immutable tag through a reviewed deployment plan
before starting the approved service. Preserve existing revisions where possible.

Application health, allowed-user Google login, authenticated API/CSRF,
persistence and business journeys remain unverified in AWS until startup.
Private S3 storage is configured; payment, messaging, OCR and other third-party
integrations need their dedicated development credentials before those flows
can be accepted. No production credentials or data were copied.
OpenAPI is a generated route reference covering methods, paths and parameters;
request/response schemas are not yet modeled. The deployed URL is reserved and
authentication-protected; the stopped backend cannot serve docs yet.

See [the infrastructure runbook](../../infra/aws/README.md) for commands,
credential boundaries, bootstrap conditions and startup/shutdown procedures.
