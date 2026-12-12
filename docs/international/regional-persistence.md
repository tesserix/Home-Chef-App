# Regional persistence and deployment

Country, state/region, city and currency reference data is stored in PostgreSQL,
not in browser storage or an application cache. Chef and delivery payout country,
customer address country, order currency/payment provider and tax snapshots are
already persistent model fields managed by the existing schema migration path.
Tax rates are persistent `tax_rates` rows; startup supplies missing baseline
country rules without overwriting admin changes.

The API runs `database.Migrate()` before accepting requests in every environment.
After GORM creates/updates the schema, it applies the embedded SQL files in
`apps/api/database/migrations/` in filename order, within a transaction. This
includes AU/NZ countries, all eight Australian states/territories, all sixteen
New Zealand regions and the Chatham Islands, regional city references, and
INR/AUD/NZD currency metadata. PostgreSQL migration locks/statements have bounded
timeouts. An SQL migration error fails startup rather than serving incomplete
reference data.

The migrations are forward-only and idempotent. Existing rows are retained with
`ON CONFLICT DO NOTHING`, including operator-edited names and disabled currencies.
Restarts, repeat deployments and promotion of the same image to production apply
the same files to that environment's own database. No development database or
credentials are copied into production. Future reference corrections should use
an additional explicit migration; do not rewrite operator-owned settings during
routine deployment. Existing database records survive image replacement.

The India PIN registry still has a postcode-only primary key. Do not insert AU
or NZ postcodes into that table: codes can overlap between countries. AU/NZ
street/postcode entry uses the country-scoped geocoder and stores the result on
the address. The city seed is a starting set, not an exhaustive street directory
or a claim that every location is serviceable.

Verification runs in GitHub Actions, including a disposable PostgreSQL 17 schema
creation and repeat-migration test, regional seed assertions and idempotency,
web checkout tests/build, and mobile test/typecheck matrices. The read-only
`node tests/international/deployed-markets.mjs` smoke test verifies the actual
development API's country/currency/GST mappings and regional city endpoints.

The AWS development images build in GitHub Actions via
`homechef-aws-build.yml`. Its OIDC role is restricted to this repository's main
branch and the four development ECR repositories. Image creation does not grant
production promotion. Development-only commits retain the existing
`[development-only]` guard on the legacy production Kargo workflow.

AU/NZ kitchen and courier scheduling uses persisted IANA timezones, including
all Australian offsets and Chatham Islands. New orders freeze their calendar;
legacy orders retain the calendar used when their capacity was reserved.
Repeated migrations preserve nonblank operator timezone choices.

Courier onboarding, Connect routing and earnings support all served markets.
AU/NZ live activation is controlled by independent SQL settings, initially off.
Stripe credentials can be added later without code changes; see
[stripe-activation.md](stripe-activation.md) for the exact secret fields,
webhooks, deployment flags and provider/device acceptance steps. Recurring meal
plans and group ordering remain India-only by existing product policy.

## Development acceptance — 12 December 2026

Application source `4edcc2647b16a519b35cd1c3998bb238125f83a5` is deployed as
`homechef-development:7`. The service-stable waiter passed; the ALB target is
healthy and all five containers run. API/BFF/edge image digests match the
immutable ECR manifests in `infra/aws/development/release.json`.

GitHub evidence:

- [ARM64 image builds and vulnerability gates; Go race/vet, PostgreSQL and web checks](https://github.com/tesserix/Home-Chef-App/actions/runs/48919271732)
- [Mobile tests and typechecks on main: eight passing jobs](https://github.com/tesserix/Home-Chef-App/actions/runs/48931886378)
- [Customer Android preview](https://github.com/tesserix/Home-Chef-App/actions/runs/48930100604)
- [Customer iOS simulator preview](https://github.com/tesserix/Home-Chef-App/actions/runs/48929340968)
- [Delivery Android preview](https://github.com/tesserix/Home-Chef-App/actions/runs/48919277941)
- [Delivery iOS simulator preview](https://github.com/tesserix/Home-Chef-App/actions/runs/48919281374)
- [Vendor Android preview](https://github.com/tesserix/Home-Chef-App/actions/runs/48928831182)
- [Vendor iOS simulator preview](https://github.com/tesserix/Home-Chef-App/actions/runs/48929344101)

Commands actually run: `go test -race ./...`, `go vet ./...`, fresh/repeated
PostgreSQL schema and upgrade tests, web `vitest run` (106 passing tests),
changed-file ESLint, web build, delivery-web tests/build, and all four mobile
Jest/typecheck jobs and Expo SDK version checks ran in GitHub. These checks now
run on main pushes and pull requests affecting mobile code or dependencies.
All six customer/vendor/delivery Android and iOS simulator preview builds
finished with artifacts; both customer/vendor iOS builds ran on GitHub-hosted
Macs after Expo quota exhaustion. No local application/container build was
performed. Local validation included `actionlint`, `terraform validate`,
saved-plan policy validation, `git diff --check` and Gitleaks.

`node tests/international/deployed-markets.mjs` passed 149 assertions against
the deployed development API. The live database-backed endpoints return all
three countries/currencies, eight Australian subdivisions, seventeen New Zealand
subdivisions including Chatham Islands, and a city reference in each new
subdivision. India GST remains 5% exclusive, Australia 10% inclusive, and New
Zealand 15% inclusive. Unsupported countries fail closed; unauthenticated
business APIs remain protected. Unsigned Stripe webhooks reach the signature
guard and are rejected for AU/NZ live and test slots through both public routes.
All five public application hosts return 200;
private docs and OpenAPI retain their Google authentication redirects.

The full infrastructure plan could not authenticate to Cloudflare. A scoped
runtime plan passed the repository policy verifier: two new task definitions,
zero actual deletions, prior revisions retained. Terraform registered those
revisions, then ECS updated only the existing development service. DNS,
identity and shared infrastructure were outside that runtime update. The
committed image tag matches the running release, so a future normal Terraform
refresh/apply converges to the same desired task definition.

Before-state captures are private local files:
`/tmp/homechef-au-nz-integration-before.json` and
`/tmp/homechef-au-nz-integration-task-before.json`. Plans and captures are not committed.

Browser inspection reached the existing account's incomplete profile onboarding;
that real profile was not changed to manufacture checkout acceptance. Rendered
AU/NZ onboarding and checkout behavior is covered by component tests. Actual
signed-in browser checkout, native-device journeys and Stripe sandbox
payment/refund acceptance remain unverified; the development provider credentials
are not configured. These checks do not approve production activation.
