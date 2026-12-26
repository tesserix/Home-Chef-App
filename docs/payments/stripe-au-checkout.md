# Australian Stripe checkout

The customer chooses online checkout or a paired reader at an Australian pickup kitchen. The server owns the amount, currency, beneficiary, platform fee and payment intent. Online checkout uses Stripe's dynamic payment methods. Availability depends on the account, connected merchant, device, currency and amount. PayTo accepts the buyer's PayID or bank details through Stripe. The QR opens the authenticated buyer's existing order. It never contains a client secret.

## Sandbox setup

1. Keep the Australian live switch off. Use a test kitchen and an Australian Express account from the same Stripe sandbox. Verify the connected account can accept charges. New AU chef onboarding requests payto_payments. Existing accounts need the capability enabled through Stripe Connect before it appears.
2. In Stripe test mode, configure the platform event destination at `https://api.fe3dr.com/api/webhooks/stripe?mode=test&market=AU`. Select payment_intent.succeeded, payment_intent.payment_failed, charge.refunded, refund.created, refund.updated, refund.failed and charge.dispute.created, updated and closed. Connected account events require their own signing secret if delivered separately. Use the chef status refresh for onboarding in that case.
3. Provision the AU sandbox secret through the approved secret store at `/fe3dr/production/stripe-au-test` with fields `secret_key`, `publishable_key` and `webhook_secret`. Pass its ARN as `stripe_au_test_secret_arn`. An empty ARN leaves the binding disabled. Confirm the test slot and webhook readiness in the admin Stripe status endpoint. Never place sandbox credentials in live slots.
4. Register the web payment domain in Stripe. For native Apple Pay, configure the Apple merchant ID and Stripe certificate, set EXPO_PUBLIC_STRIPE_MERCHANT_ID at signing time and verify the signed entitlement. Test Google Pay on a supported Android device. Use a signed native build for wallet acceptance.
5. For an optional supported Stripe smart reader, pair it to the platform's Australian Terminal location. Set the platform setting `stripe.AU.reader.test.<chef UUID>` to that reader's ID. The kitchen owner enters a pickup order number on the vendor Orders screen. A separate status check never starts another reader action. A smart reader is distinct from phone-only Tap to Pay.

## Release checks

- Verify the production task baseline, listener priorities and drift against the owning Terraform configuration. The previous kitchen release workflow is pinned to a different revision. Never use it to publish this change.
- Verify the signed callback reaches the intended test slot. Check the AU test kitchen on the production API, authenticated order details on phone and desktop, and a verified successful order before enabling live traffic.
- Exercise PayTo success, decline, timeout and insufficient funds. Test card success, 3DS, rejection, delayed completion and network loss. A bank challenge or pending reader must leave the kitchen queue untouched.
- Replay a signed success and retry customer verification. Confirm a single paid event, a single chef notification and the original amount in cents. Check that a wrong account, currency, stale signature, mismatched amount or paid order cannot be charged through a second path.
- Confirm full and partial refund, failed refund, payout reversal, dispute and missed-webhook reconciliation with test data. Verify the platform fee and destination balance in Stripe. Never route failed payments to another provider automatically.
- If a reader fails, check the existing intent and reader action before any new order. A confirmed cancelled intent is terminal. Escalate late captures on closed orders to payment operations.

Provider references include [PayTo](https://docs.stripe.com/payments/payto), [Connect](https://docs.stripe.com/connect/account-capabilities), [wallet domains](https://docs.stripe.com/payments/payment-methods/pmd-registration) and [Terminal testing](https://docs.stripe.com/terminal/references/testing).

## Encrypted credentials

Apply the reviewed stripe_credentials migration before enabling the vault. Provision a dedicated, cryptographically random 32-byte key encoded as standard base64 in AWS Secrets Manager at /fe3dr/production/stripe-vault. Set stripe_vault_key_arn to its ARN. The API alone receives STRIPE_VAULT_KEY. Keep independent recovery access to this key for database restores. Changing the key requires a coordinated re-encryption migration. Never overwrite it in place.

The platform admin endpoint accepts a complete matching secret, publishable and webhook key set per market and mode. Existing external credentials remain a fallback for unconfigured slots. A decryption failure blocks that slot. Allow up to five minutes for previously cached platform clients on other replicas to expire.

The vendor portal can store an optional restricted account key. Only a kitchen owner can save it, and Stripe must confirm its account and country. Express accounts without API keys continue to use hosted onboarding. Vendor keys never replace platform credentials for Connect charges, refunds or webhook verification. The API returns configuration status only. A new Connect account, country or mode gets an independent record.

Before production release, verify ownership, key rejection, paused writes and ciphertext recovery in an isolated test kitchen. Keep request bodies out of proxy logs, traces and analytics. Never paste keys into tickets or chat.

## One customer cancellation rehearsal

Use an Australian test kitchen and an allowlisted customer. Leave the public market switch off. An AU test kitchen with no separate Connect account may use its own successfully paid practice account for test checkout. The practice intent stays private. Customer checkout always requires a new order intent, matching sandbox publishable key and a fresh payment. The kitchen and order must both be in test mode.

1. In the vendor app use Menu and choose an approved dish with the desired service date. Check Capacity & cutoffs for an available dinner window. Daily menu under Tiffin plans is a separate flow. Respect closed days and cutoffs.
2. In the customer app select the kitchen, date and dish and check out only that date. Complete the Stripe test payment. Confirm one paid order in the vendor queue. Leave it unaccepted.
3. In the customer order details request cancellation. Check the displayed fee and estimated refund before confirming. The platform fee is retained. Verify the original payment method, refund amount, cancelled timestamp and availability of the released serving. A pending refund must remain unconfirmed until Stripe reports success.
4. A second cancellation must not submit a second Stripe refund. For an accepted order the kitchen reviews the request. Ready, delivering and delivered orders use the relevant support flows instead.
