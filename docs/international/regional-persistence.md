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

AU/NZ remain planned markets. Stripe credentials and supported Connect settlement
corridors, actual sandbox payment/refund acceptance, and release approval are
still required before activation. Persisting reference data does not activate
payments or prove legal/regulatory readiness. Existing courier onboarding,
regional scheduling and recurring/group payment parity require further launch
work; the current change establishes country-safe address entry and checkout.
