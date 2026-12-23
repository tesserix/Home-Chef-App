# Fe3dr production

The management profile `tesserix-management-ops` owns encrypted Terraform state. Its provider assumes the production organization role in account `838547582458`, region `ap-south-1`. Shared networking, the Postgres client security group and the image publishing role live in `aws-foundation/shared/prod`. The development deploy role has an independent root in `aws-foundation/shared/development/fe3dr-deploy`.

## Deploying

Run `terraform init`, `terraform validate`, `terraform test`, and `terraform plan -out=release.tfplan` here with the management profile. Review the plan before applying it. Keep plans private. Image uploads use `fe3dr-production-deploy` and immutable ECR digests pinned in `runtime.tf`. Run `npm ci` and `npm run diff:production` in the sibling sst directory with the production operations profile to check references to existing resources. SST reads Terraform-owned infrastructure.

## Database

Only use the bootstrap for the approved initial setup of a fresh database. It refuses an existing role, database or runtime secret version. The script uses the production operations profile and PostgreSQL client over SSM to prod-nat, forwarding localhost port 25483 to the production endpoint on 5432 with hostname verification. Set the client tools on PATH. The application runs its schema migrations at startup. Keep the initialization flag set after success to retain the Terraform marker. Do not rerun bootstrap after partial success. Inspect role, ownership, privileges and secret version metadata first.

Run `python3 -m unittest test_database` against disposable local PostgreSQL 17 and `node --test mobile.test.mjs` for the store routing contract.

## Identity and routing

Both providers must allow `https://login.fe3dr.com/oauth2/idpresponse`.
Keep the original callback for installed customer builds until they are retired
(`https://fe3dr-production-838547582458.auth.ap-south-1.amazoncognito.com/oauth2/idpresponse`).
Admin and Vendor start authorization at `admin-login.fe3dr.com` and `vendor-login.fe3dr.com`.
CloudFront checks the native callback and client before redirecting to Cognito.
Exchange codes at `login.fe3dr.com`. Run `terraform output -json clients | python3 check-login.py` to test the redirects without signing in.

The API queues first-time customer, vendor, delivery and internal user notices in the same database transaction as account creation. The outbox relay delivers to #fe3dr-support using the encrypted SSM parameter `/fe3dr/production/slack/signup-webhook`. Verify NATS connectivity and relay startup after deployment. Keep webhook values out of logs and Terraform variables.

Configure a Fe3dr Google web OAuth client and a Fe3dr Apple Services ID for team `2CRHRRYBPL`. Store provider configuration as SecureString parameters under `/fe3dr/production/auth/` using the six suffixes in `mobile.tf`. Protect Terraform state and plan access because federation configuration contains sensitive values. Set federation_ready only after verifying both registrations. The customer callback is `homechef-customer:/auth/callback`.

The ECS task is private. Proxied CNAMEs for fe3dr.com and api.fe3dr.com point to the production ALB. Both hosts serve the mobile API only. Requests to / return 404. The listener forwards allowlisted session routes to port 8081, strips /bff from /bff/api/v1/ for the BFF, and forwards guest GET requests to port 8000. See edge.tf for the route list.

Run `python3 check-origin.py ALB_HOSTNAME` before a cutover and `python3 check-origin.py` to verify both public hosts. Test Google on both platforms and Apple on iOS, including refresh and logout on a real device. Cognito can redirect a manually constructed Android authorization request to Apple. The BFF must also validate the signed provider identity against the app client.

Keep iOS on TestFlight. The release profile targets Google Play internal testing.

## Building the authentication service

From the repository root, use the AWS image and verify its startup contract before publishing.

```sh
docker build --platform linux/arm64 -f infra/aws/Dockerfile.auth-bff -t fe3dr-auth:release .
docker image inspect fe3dr-auth:release --format '{{json .Config.Entrypoint}}' | grep -F '/app/entrypoint.sh'
docker run --rm --entrypoint /bin/sh fe3dr-auth:release -c 'test -x /app/auth-bff && test -r /app/entrypoint.sh && test -w /tmp'
```

The AWS entrypoint writes the ECS product registry to /tmp/products.json. The generic service Dockerfile does not load that registry. Check the new revision reaches steady state and both target groups are healthy before considering the rollout complete.

## Production portal release

Run SST from `infra/aws/sst` in account 838547582458. Review `npm run diff:production` before `./node_modules/.bin/sst deploy --stage production`. The stack builds the ARM64 public version Lambda from the API module. Only the exact public mobile version endpoint uses it. Session, authenticated API, WebSocket and event processing still depend on the private backend.

Run `bash sites/publish.sh` to publish Customer, Vendor and Delivery. Each portal has its own prefix in the private, versioned S3 bucket. Upload new chunks before HTML and retain older chunks for open tabs. CloudFront excludes API, session and health responses from caching. The viewer function maps SPA navigation to the correct index using the requested host. Use `node --test sites/edge.test.mjs` and `python3 ../production/check-web.py`. A distribution change needs a direct check with the approved distribution hostname before the Terraform DNS rollout.

For recovery, retain the previous web revision and its original routing until verification. A rollback requires approval. Restore the desired web count to one through SST and confirm all portal routes directly against the load balancer before changing DNS back through Terraform. An ECS task count of one on the backend still leaves a failure window while ECS replaces an unhealthy task.
