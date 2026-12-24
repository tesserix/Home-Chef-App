# AU/NZ Stripe configuration

The integration is deployable with no Stripe credentials. Country/region,
timezones, order currency/provider, Connect account IDs, launch switches and
courier transfer jobs persist in PostgreSQL. API credentials stay in managed
secret storage. Each environment owns its database and secrets.

AU and NZ have independent live/test slots; neither falls back to another
country or the legacy global Stripe slot. Use Stripe platform accounts approved
for the corresponding country, Connect Express and the required settlement
corridors. Existing orders select their account from immutable currency and mode.
Changing the kitchen's country cannot redirect an existing payment/refund.

## Add keys later on AWS development

The runtime secret is `/homechef/development/runtime` in account `737498657979`,
region `ap-south-1`. Add these JSON fields for each country (`au` or `nz`) using
the AWS Secrets Manager console or another approved secret-writing mechanism:

| Secret JSON field | Runtime environment variable |
| --- | --- |
| `stripe_au_secret_key` | `STRIPE_AU_SECRET_KEY` |
| `stripe_au_publishable_key` | `STRIPE_AU_PUBLISHABLE_KEY` |
| `stripe_au_webhook_secret` | `STRIPE_AU_WEBHOOK_SECRET` |
| `stripe_au_key_id` | `STRIPE_AU_KEY_ID` |
| `stripe_au_test_secret_key` | `STRIPE_AU_TEST_SECRET_KEY` |
| `stripe_au_test_publishable_key` | `STRIPE_AU_TEST_PUBLISHABLE_KEY` |
| `stripe_au_test_webhook_secret` | `STRIPE_AU_TEST_WEBHOOK_SECRET` |
| `stripe_au_test_key_id` | `STRIPE_AU_TEST_KEY_ID` |

Repeat with `nz` / `NZ` for New Zealand. Key IDs are non-secret account/slot
identifiers. Live slots require matching live secret/publishable keys for live
checkout; test slots reject live credentials. Do not put values in Terraform,
GitHub variables, source files, documentation, or SQL.

After the complete fields exist, set `stripe_markets_ready = ["AU", "NZ"]`
(or just the configured country) in the owning Terraform configuration and
redeploy development. The default is empty, so ECS never requests nonexistent
secret fields. Secret rotation requires a new task launch; changing secret
values alone does not refresh ECS environment variables.

Webhook endpoints for development:

- AU live: `https://api.dev.fe3dr.com/api/webhooks/stripe?market=AU&mode=live`
- AU test: `https://api.dev.fe3dr.com/api/webhooks/stripe?market=AU&mode=test`
- NZ live: `https://api.dev.fe3dr.com/api/webhooks/stripe?market=NZ&mode=live`
- NZ test: `https://api.dev.fe3dr.com/api/webhooks/stripe?market=NZ&mode=test`

Subscribe to `payment_intent.succeeded`, `payment_intent.payment_failed`,
`charge.refunded`, `refund.created`, `refund.updated`, `refund.failed`, `charge.dispute.created`, `charge.dispute.updated`, `charge.dispute.closed`, and Connect `account.updated`. Register the
matching signing secret in its market/mode slot. Signatures and event currency/
country are checked before processing. Order completion is transactional and
replays cannot complete the order twice.

The existing protected admin Stripe status/key APIs accept `?market=AU` or
`?market=NZ` plus `mode`. Their key-writing path requires the configured
application secret backend; AWS development uses ECS-managed injection above.

## Activation and acceptance

SQL settings `markets.AU.live_enabled` and `markets.NZ.live_enabled` default to
`false`. Use the existing authorized admin settings API to set the desired key
to string `true` after acceptance. Missing/unreadable/invalid settings block new
live checkout. Startup migrations insert only missing defaults and preserve
activation across restarts, redeployments and promotions. Public market discovery reads the same SQL activation flags. Test kitchen checkout
uses the country's test slot without turning on live trading.

Connect onboarding uses the saved profile country. It reuses the existing
account and supplies a stable account-creation idempotency key. Couriers must
complete Stripe payout verification before finishing the payout step. Missing
keys return a recoverable unavailable state and preserve the application.
Real couriers cannot accept sandbox orders or another market's orders.

The first migration persists `payouts.driver_stripe_cutover_utc`. The worker
excludes deliveries completed before that instant, since the old one-shot
implementation did not save Stripe transfer references. Historical courier
settlements require separate reconciliation; redeployments preserve the cutover.

Courier transfers are reconstructed from delivered paid orders and stored in
`driver_stripe_payouts`, including original destination, amount, currency, mode,
attempt time and provider transfer ID. The scheduled worker retries with one
stable idempotency key, validates the original payment, and stops uncertain
retries after 23 hours (`review_required`) rather than risking a second transfer
outside Stripe's idempotency retention window. Operators must reconcile those
records with Stripe before taking any further action.

GitHub contract fixtures exercise the integration without making provider
calls. After keys are added, actual Stripe test-mode success, decline, 3DS,
webhook redelivery, refund and Connect payout acceptance must be run against
the configured accounts. Preview native builds point at development. Physical
iOS/Android acceptance requires installed builds and test identities; CI
component tests do not establish real device or live payment acceptance.
Production rollout/activation remains a separately authorized operation.

Preview native binaries use `preview-<Git commit>` as their runtime version,
computed identically by GitHub and EAS. This avoids differing local/cloud
fingerprint resolution while retaining the configured policy for store builds.

Previews can also compile on GitHub-hosted runners when Expo's monthly build
quota is exhausted. Dispatch `homechef-mobile-build.yml` on `main` with the
desired app and `submit=false`:

| Builder | Platform | Profile | Artifact |
| --- | --- | --- | --- |
| `github-android` | `android` | `preview` | APK |
| `github-ios-simulator` | `ios` | `preview-simulator` | Simulator app archive |

Artifacts are retained for 14 days. The EAS `--local` flag in these modes means
the GitHub runner; it performs no build on a developer's computer. Store
submission is disabled for both modes. Expo-hosted builds must reach `FINISHED`
with an artifact for the requested platform and source commit; cancelled builds
cannot satisfy verification even if the EAS CLI returns exit code zero.

Stripe React Native 0.81.0 declares its issuing SDK as compile-only. The locked
Gradle patch excludes its restricted issuer-only transitive dependencies, and
the customer Android R8 rule covers absent classes only in
`com.stripe.android.pushProvisioning`. Checkout uses the standard payment SDK.
