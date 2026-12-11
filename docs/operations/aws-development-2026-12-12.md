# AWS development deployment record — 12 December 2026

## Target and release

Canonical application: https://dev.fe3dr.com/.
API documentation: https://api.dev.fe3dr.com/docs/.
App/admin/vendors/delivery subdomains also use `dev.fe3dr.com`.
Legacy `homechef-dev.tesserix.app` hosts redirect to the corresponding Fe3dr hosts;
legacy certificates and DNS resources were retained. Production apex is unchanged.

AWS account `737498657979`, region `ap-south-1`, ECS cluster/service
`homechef-development`. Release source, immutable ECR manifest digests and
running revision are recorded in
[`release.json`](../../infra/aws/development/release.json).

The deployment shares VPC `vpc-0bdd0f13b1cb22fdd`, RDS
`development-shared-postgres` and the existing NAT. Dedicated private subnets:
`subnet-05c2c39259084bf0e` (`10.40.100.0/24`) and
`subnet-0166ea6a7dccba265` (`10.40.101.0/24`). It uses only database
`homechef_development` and application role `homechef_app`.
The owner approved database creation and initial migrations. Bootstrap task
`af83af9c713741a0acbd116c238839cd` exited zero. No other database was migrated.
API startup migrations and the loyalty expiry schema were verified.

The scheduler is enabled at `cron(0 14 * * ? *)`, `Etc/UTC`: fixed midnight
AEST (UTC+10), including Melbourne daylight saving. Its sole target sets this
ECS service's desired count to zero, stopping the entire development app/API.
Shared RDS/NAT and ALB/DNS/identity/storage remain provisioned. No automatic
morning startup is configured. Terraform ignores the scheduled desired count.

## Google authentication

Google project `tesseracthub-480811` has the dedicated client
`fe3dr-development-cognito`. The supplied client is stored in AWS Secrets
Manager `/homechef/development/google-oauth`, with its existing version pinned;
no credential rotation occurred. Google client label was saved and verified.
Its redirect URI remains the Cognito federation endpoint:
`https://homechef-development-737498657979.auth.ap-south-1.amazoncognito.com/oauth2/idpresponse`.
Cognito application/ALB callback URLs use the canonical Fe3dr hosts.

Only documentation access is restricted to verified Google identities with these emails:

- `samyak.rout@gmail.com`
- `mahesh.sangawar@gmail.com`

The Cognito trigger distinguishes the public application client from the private
docs client at signup, login and refresh. Ordinary application login accepts
verified Google users without an email allowlist. Native password flows remain
disabled. The ALB gates only API `/docs`, `/docs/*` and the docs OAuth callback.
Application pages are public; business APIs retain their normal authentication
and authorization. Existing admin-role allowlisting remains. BFF cookies
use distinct `hc_dev_*` names, scoped to `.dev.fe3dr.com`; the ALB cookie is
`HomeChefDevelopmentAccess`. WAF rate limiting precedes the ALB.

Fresh-account login previously failed because the signed internal provisioning
request attempted to load an already-existing local user. The internal upsert
route now requires a fresh identity/body-bound HMAC without local-user hydration
or bearer fallback. Ordinary user-session account-status checks are unchanged.
The real PostgreSQL regression test reproduced HTTP 401 before the fix and
HTTP 200 with one persisted user/identity after initial and repeated login.

## Validation evidence

Commands actually run and passed across this release:

- API/BFF `go test -race ./...`, `go vet ./...`, `go build ./...`.
- Real disposable PostgreSQL 17 bootstrap tests, fresh initial migration/retry,
  loyalty table checks and `TestInternalUsersCognitoBootstrapPostgres`.
- `TestBFFServiceAuthRequiresFreshHMACWithoutBearerFallback`: valid, unsigned,
  stale, tampered body/role, cached marker, bearer-only and empty-key cases.
- BFF alias-host callback regression; landing tests, typecheck and lint.
- `node --test infra/aws/functions/access.test.mjs`: 19 tests passed, including public app/private docs client separation.
- Actual deployed Lambda synthetic invocations: both approved emails accepted;
  outsider, unverified and local signup rejected; allowed and denied refresh
  checked. These invocations do not create Cognito users.
- `pytest -q infra/aws/scripts/test_verify_plan.py`: eight tests passed.
  `python3 -m pytest` was unavailable in the default Python; the installed
  `pytest` command passed.
- `terraform validate`, `actionlint`, saved-plan policy inspection before apply.
  Existing task revisions retained; zero actual resource deletions.
- Four Linux ARM64 images built and published. Trivy scans for each reported
  zero HIGH/CRITICAL findings using the completed local vulnerability database.
- `python3 infra/aws/scripts/test-edge.py --tag <release source>`: all frontend
  hosts, actual JS/CSS loading, customer SPA fallback, docs/assets, internal
  route refusal, security headers and query redaction passed.
- Gitleaks scans passed. Credential values were not committed or printed.
- OpenAPI 3.1 validation: 514 paths, 584 operations, canonical Fe3dr server URL.

## Acceptance and limitations

Before the final docs-only policy adjustment, real Samyak Google login reached
`/user-info` profile onboarding and authenticated Swagger documentation loaded.
Final post-adjustment browser acceptance is recorded below. Mahesh's actual Google
browser sign-in requires his account/session; policy acceptance is independently
verified without impersonating him.

Payment, messaging, OCR and other third-party business flows have not been
accepted; their dedicated development credentials are not configured. No
production credentials or data were copied. OpenAPI currently documents routes,
methods and parameters; request/response schemas remain unmodeled.

See [the infrastructure runbook](../../infra/aws/README.md) for bootstrap,
credential boundaries and startup/shutdown commands. Original task definitions
were captured under `/tmp/homechef-activation-backup` before activation.
