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


## Final prepared release after all PR integration

All twelve original PRs are resolved: four merged, eight closed as superseded by
newer dependency versions. The combined code and regenerated route reference
are built from source commit `6c9c95a751f009a700f8b86b2bbbc789608a3b8b`.
The four published immutable manifests are recorded in
[`release.json`](../../infra/aws/development/release.json). These supersede the
initial artifacts above and remain **prepared**, not running.

The clean-checkout rebuild caught an ignored public RDS CA bundle. It is now
tracked and checked in CI; its bytes match the official AWS global trust store
(SHA256 `90a6f1a7978a1b1b096dca6c57511ca48d3b8cf052f8e704baf358f34ea2f21b`).
All four final ARM64 builds and the edge HTTP smoke passed. The OpenAPI 3.1
validator accepted 514 paths/584 operations. A post-apply Terraform plan
reported zero creates, updates or deletes. ECS remains desired/running zero;
no live RDS bootstrap or migration has occurred.

Trivy image vulnerability scans of all four final images reported zero HIGH or
CRITICAL findings. The first API scan hit a scanner crash while concurrent scans
updated their shared vulnerability database; it passed when rerun against the
completed database with `--skip-db-update`. Reports are retained under
`/tmp/homechef-final-trivy-*.json` in the operator workspace.


## Approved activation

The owner explicitly approved the isolated database/role creation and initial
HomeChef migrations. On 12 December 2026, the bootstrap task
`af83af9c713741a0acbd116c238839cd` exited zero and confirmed the isolated
`homechef_development` database and `homechef_app` role on the named shared RDS.
New task revisions use the final prepared image tag. Existing task revisions
were retained; originals are captured under `/tmp/homechef-activation-backup`.
Application startup and readiness verification follow this successful bootstrap.


## Canonical Fe3dr development domain

The owner requested `dev.fe3dr.com`; all active application/API origins,
authentication callback URLs, cookie scope, asset URLs and OpenAPI server URLs
now target that domain and its app/admin/vendors/delivery/api subdomains. The
verified Cloudflare parent zone is `fe3dr.com`. Original domain objects are
retained for reversible cutover and will redirect to the canonical Fe3dr hosts.
Development BFF cookies have distinct `hc_dev_*` names to isolate them from
production sessions on the parent Fe3dr domain.

Live verification also found and reproduced two application issues: the initial
schema omitted the loyalty earn-batch table, and Cognito alias-host logins used
the first host's callback instead of the initiating host. Both are fixed with
regression coverage. A real fresh PostgreSQL 17 migration and its retry pass;
all API/BFF race suites, vet/build pass. CI now exercises the fresh-schema case.

The edge smoke test now loads customer/portal JavaScript and CSS bundles and
checks the customer-login SPA marker. This reproduced the previous named-location
fallback to the landing page and the S3 proxy shadowing Vite bundles. The new
nginx routing serves frontend bundles from their app roots and restricts the
S3 asset proxy to the API origin. Final cutover acceptance is recorded below
after the new certificate, images and service are deployed.
