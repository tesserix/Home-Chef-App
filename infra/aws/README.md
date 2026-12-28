> **Retired on 28 December 2026.** The development stack, database and manual controls have been removed. Treat the following development instructions as historical only. See [production](production/README.md) for the separate production environment.

# HomeChef AWS development

This repository owns the HomeChef development deployment in AWS account
`737498657979`, region `ap-south-1`. Use the `tesserix-development` profile.
The existing VPC `vpc-0bdd0f13b1cb22fdd`, NAT and RDS instance
`development-shared-postgres` remain platform-owned. HomeChef creates private
subnets `10.40.100.0/24` and `10.40.101.0/24`, its own ECS service, ALB,
Cognito pool, storage, secrets, DNS and shutdown scheduler.

## Access

Application pages are public and ordinary login accepts verified Google users
without a development email allowlist. Existing admin-role restrictions remain.
Only `https://api.dev.fe3dr.com/docs` and `/docs/*` (including OpenAPI JSON and
Swagger assets) require the separate ALB Google session restricted to
`samyak.rout@gmail.com` and `mahesh.sangawar@gmail.com`. The docs OAuth callback
is protected by the same rule. API business routes retain their normal
application authentication, role and ownership checks.

The shared Cognito trigger distinguishes the existing application and docs client
IDs. `cognito_client_ids` pins these public IDs; client postconditions reject a
mismatch. This avoids a Terraform pool/trigger/client dependency cycle. Signup,
login and refresh enforce verified Google identity for both clients, applying
the email allowlist only to docs. Missing/unknown clients fail closed. Production has a separate Cognito user pool and state.

The Google client is stored at `/homechef/development/google-oauth` in Secrets
Manager. `configure-google.py` retrieves its pinned version directly; credentials
never enter Terraform state. The callback is the Cognito pool domain's
`/oauth2/idpresponse`, not an application URL. Do not commit downloaded client
JSON or include credentials in command arguments or logs.

`/homechef/development/runtime` holds a generated HomeChef-only database
password, BFF HMAC key and session encryption key. Its value must be created
once outside Terraform, never rotated by a routine deployment. The application
execution role cannot read the shared RDS administrator secret. Only the
separate, one-off bootstrap execution role can inject it.

## Provision and validate

Verify `aws sts get-caller-identity` and the exact region/target before changes.
Terraform uses the existing encrypted platform state bucket with a separate
`homechef/development/runtime.tfstate` key. Cloudflare credentials are supplied
in the operator environment, never tfvars. State access is privileged because
Cognito's confidential ALB client secret is provider-managed state.

```sh
terraform -chdir=infra/aws/development init
terraform -chdir=infra/aws/development validate
terraform -chdir=infra/aws/development plan -out=/tmp/homechef-development.tfplan
terraform -chdir=infra/aws/development show -json /tmp/homechef-development.tfplan > /tmp/homechef-development-plan.json
python3 infra/aws/scripts/verify-plan.py /tmp/homechef-development-plan.json
terraform -chdir=infra/aws/development apply /tmp/homechef-development.tfplan
```

Initial provisioning deliberately leaves ECS desired count at zero. The task
must not be started before explicit approval to create `homechef_development`
and `homechef_app` and execute the API's initial schema migrations. Starting the
API runs migrations automatically. This is never authorization to migrate,
replace or rotate anything in another logical database.

The prepared immutable image set is recorded in `development/release.json`; its
status is not evidence of a running deployment. Keep it stopped until the named
database approval.

Build with `python3 infra/aws/scripts/build-images.py --tag <git-sha>` using the
owned Colima Docker context. The edge builder mounts the user's npm configuration
as a BuildKit secret; credentials are not copied into the image. Publish to the
four immutable ECR repositories and set `image_tag` to the tested commit SHA.
Run the bootstrap task only after the named database approval, with an explicit
`--apply` command override and the private subnet/runtime security group. Its
default command only describes the plan. Check its exit code and logs before
starting the application. Bootstrap verifies the account, exact RDS hostname,
TLS, role privileges, ownership, credentials and database ACL on retries.

## Runtime and shutdown

The app uses Fargate ARM64 (0.5 vCPU, 2 GiB). Its API/BFF/edge, ephemeral Valkey
and NATS run together. Assets and private documents persist in separate private,
encrypted, versioned S3 buckets. Asset URLs use the authenticated API origin;
private documents use short-lived signed URLs. Sessions and development NATS
state are ephemeral. Shared RDS availability follows the platform's schedule.

The scheduler sets only `homechef-development` ECS desired count to zero daily
at **14:00 UTC = 00:00 AEST, fixed UTC+10**. It does not follow Melbourne DST and
does not stop shared RDS, NAT or other products. This implements compute shutdown;
ALB, DNS, storage and Cognito remain provisioned and incur baseline charges.
There is no automatic morning startup. Terraform ignores desired-count drift
so a routine apply does not undo the scheduled shutdown. After database approval,
an operator can explicitly start the service with `ecs update-service` and
`--desired-count 1`; record the tested image and health outcome.

## Verification

```sh
node --test infra/aws/functions/access.test.mjs
pytest -q infra/aws/scripts/test_verify_plan.py
ruff check infra/aws/scripts
python3 infra/aws/scripts/test-db-bootstrap.py
```

The PostgreSQL test uses an owned disposable PG17 container and an RDS-like
non-superuser administrator; it never connects to AWS. API and BFF changes also
require `go test -race ./...`, `go vet ./...` and `go build ./...` in each module.
Generate docs with `go run ./cmd/openapi --output ../../infra/aws/docs/openapi.json`
from `apps/api`. OpenAPI currently documents registered paths, methods and path
parameters, not complete request/response schemas. Swagger's API request button
creates a BFF session; unsafe requests use its CSRF token.

After deployment, verify certificate/DNS, public application pages, docs/OpenAPI Google redirects, both documentation
users, docs outsider refusal, ordinary Google login, healthy ECS and
ALB targets, application session/CSRF and persisted upload/download behavior.
Unit tests alone do not establish these deployed acceptance outcomes.
