# Vendor payments in Australia and New Zealand

## Decision and scope

The vendor sells the meal. For new, eligible, single-kitchen orders Fe3dr creates a direct PaymentIntent in that vendor’s Stripe account. Stripe deducts processing costs under Stripe-owned pricing and pays the vendor on its normal bank schedule. Fe3dr collects no application fee, customer platform fee or commission. Stripe controls payout timing. The existing India gateway and prior orders retain their settlement paths. This does not introduce PayID or a surcharge.

## End-to-end plan

1. **Provision each country independently.** Confirm Connect eligibility for the platform, domestic AUD or NZD payments, full dashboard access, fee and loss responsibility, legal seller and receipt/tax terms with Stripe. Configure market-specific test keys and a separate signed Connect destination for connected-account events. Never put vendor secrets on a device. Keep live markets disabled.
2. **Vendor onboarding.** Use the authenticated kitchen owner and registered payout country. Create a full-dashboard Accounts v2 merchant under Stripe-owned pricing, then let Stripe collect identity and bank details. Check account country, charges, payouts and controller before checkout. Existing Express accounts must be reviewed separately. No automatic credential promotion or silent re-linking.
3. **Quote and reserve.** Calculate the same fee-free pricing for quote and order. Allow pickup and kitchen delivery, block courier dispatch and unsupported subsidies. Persist the original connected account, mode, currency and total before initiating payment. An empty account snapshot denotes the original routing. Keep old retries and refunds on their original account.
4. **Collect.** Create and read intents with Stripe-Account and per-order idempotency. Never request a destination transfer or deferred payout. Return the account context with the public key and client secret to PaymentSheet or Stripe.js. The server, never the customer, selects the account.
5. **Confirm and reconcile.** Verify signed events against the market, mode, account and order. Validate the captured amount, currency and intent before marking paid. Reuse the atomic paid transition and outbox for vendor notifications. Fetch under the same account on customer verification, retries and background sweeps. Record disputes and use account-scoped refunds without transfer reversals.
6. **Verify before rollout.** Run hosted Go tests, Postgres reservations, web and mobile checks. In both country sandboxes test two vendors, cancellation, duplicate callbacks, delayed webhook recovery, partial and full refunds, dispute, and failed onboarding. Compare the connected balance transaction against the vendor receipt and confirm no platform credit or payout job. A mock or destination-charge practice receipt alone is insufficient.
7. **Release separately.** Back up and approve the additive database change. Deploy compatible readers and clients first. Enable a test market, then one live country only after approval and reconciliation. Monitor charge failures, unmatched events, refunds, duplicate payouts and customer order totals. Stop new orders with the market switch if unhealthy. Keep connected webhooks, original account mappings and refund access until all outstanding payments have settled. Never roll back to readers unaware of the account snapshot.

## Configuration and acceptance

The release is opt-in. Each row needs its own market credentials, Connect signing secret and switch. Use the existing encrypted platform credential store for the market key pair. Inject Connect endpoint secrets from the deployment secret manager. Never reuse a platform webhook secret. The live market and provider must also be enabled.

| Market | Enable only after readiness checks | Connect signing secret | Connected-account event destination |
| --- | --- | --- | --- |
| Australia test | STRIPE_AU_TEST_DIRECT_CHARGES | STRIPE_AU_TEST_CONNECT_WEBHOOK_SECRET | /api/webhooks/stripe?market=AU&mode=test&connect=1 |
| New Zealand test | STRIPE_NZ_TEST_DIRECT_CHARGES | STRIPE_NZ_TEST_CONNECT_WEBHOOK_SECRET | /api/webhooks/stripe?market=NZ&mode=test&connect=1 |
| Australia live | STRIPE_AU_LIVE_DIRECT_CHARGES | STRIPE_AU_LIVE_CONNECT_WEBHOOK_SECRET | /api/webhooks/stripe?market=AU&mode=live&connect=1 |
| New Zealand live | STRIPE_NZ_LIVE_DIRECT_CHARGES | STRIPE_NZ_LIVE_CONNECT_WEBHOOK_SECRET | /api/webhooks/stripe?market=NZ&mode=live&connect=1 |

Subscribe to snapshot events for account.updated, payment_intent.succeeded, payment_intent.payment_failed, charge.refunded, refund.created, refund.updated, refund.failed and charge.dispute.created, updated and closed. Maintain the platform destination for historical orders. Restrict keys to the capabilities required for account creation, onboarding links, capability reads, connected-account payment intents and refunds. Validate permissions with Stripe before switching a flag to `true`.

1. Approve and apply the additive runtime migration `202612270002_direct_stripe.sql` before updating readers. Preserve the account column and practice receipts even if rollout stops. Disable new payments using the provider gate before changing routing. An unset direct switch selects the existing routing for new orders.
2. Ship the web and customer mobile changes together. Older apps cannot confirm intents belonging to a connected account. Check the minimum supported version before live enablement. Require an approved merchant transition for existing Express kitchens. A direct order cannot use an Express account.
3. In each market use vendor settings to complete Stripe test onboarding and a 12.50 practice payment. Confirm a separate receipt and no meal order. Use a test-mode kitchen and customer for actual order tests. A live kitchen cannot spend the practice receipt or promote test credentials.
4. Place a future pickup and a kitchen-delivered order in local currency. Confirm the food price, delivery fee, tax, tip and zero Fe3dr fees. Test customer cancellation and vendor-initiated partial refunds, replay a webhook and compare the order, vendor Stripe balance and notifications. Test cross-kitchen and cross-mode rejection. Direct reader payments, courier disbursements, platform-funded discounts and wallet credit are outside this release.
5. Capture the Stripe test intent and connected account references for review in a restricted environment. Do not accept live terms or enable a live market during CI. Hosted tests use a disposable PostgreSQL database and simulated Stripe HTTP responses. They cannot prove bank settlement, Stripe eligibility or live key permissions.

[Stripe direct charges](https://docs.stripe.com/connect/direct-charges) · [Connected account configuration](https://docs.stripe.com/connect/accounts-v2/connected-account-configuration) · [Connect webhooks](https://docs.stripe.com/connect/webhooks)

## Vendor UAT on the production deployment

In vendor Settings, open Stripe payments for an AU or NZ kitchen. The two controls select which Stripe account the owner is working with. The browser remembers this view per tab, user and kitchen. The API authenticates the kitchen independently. No screen selection changes storefront visibility, public orders, refunds or account ownership.

1. Choose Sandbox. Use test data on Stripe, then return to the same kitchen. Confirm the sample amount is AUD 12.50 or NZD 12.50. Submit the test card once and refresh to verify the stored practice receipt. Check that order counts, payouts and live credentials are unchanged.
2. Switch to Live. An unconfigured country must show its setup blocker. A test kitchen cannot start live onboarding. A disabled provider, missing signing secret or missing live key must block activation. Never substitute a test key.
3. After separate live rollout approval, connect the business through Stripe and verify the merchant, fees, payouts and account country. For a new connection, activate the verified account explicitly before accepting direct orders. Check that returning to Sandbox preserves the receipt. Switching views does not stop a live kitchen taking orders.
4. For customer checkout UAT use the existing admin-managed test kitchen and authorised viewer accounts. A private practice payment does not run the customer order lifecycle. Never switch a trading kitchen into admin test mode for a routine Stripe check.
