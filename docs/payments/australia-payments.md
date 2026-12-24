# Australia payments: end to end

Proposed design, not built unless marked "today". Companion to
[ADR 0005](../adr/0005-multi-provider-payment-gateway.md). Checked 2026-12-24.

## 1. Who gets the money

### Today

**India (Cashfree).** The customer pays the platform, never the chef. The whole amount
lands in the platform's merchant account. The chef is paid later, either by Cashfree Easy
Split at release (off by default) or by a weekly Monday to Sunday statement, then a payout
batch an admin approves (auto-disburse is off by default).

**Australia (Stripe).** The customer pays on the platform's Stripe account, but the charge
is a destination charge: the chef's share moves to the chef's Stripe account at payment
time. The platform keeps a fee and does not choose the pay date. No payout schedule is set
in our code.

### Proposed for Australia: platform collects, pays on a schedule

```mermaid
flowchart LR
  C[Customer pays] --> P[Platform balance]
  P --> H[Delivered, confirmation window, maturation]
  H --> S[Weekly statement per chef]
  S --> B[Payout batch, admin approves]
  B --> K[Chef's bank]
```

| | Stripe | Tyro / Zeller |
|---|---|---|
| Collect | Charge on platform account, no transfer yet | Sale into the platform's merchant account |
| Pay the chef | [Transfer](https://docs.stripe.com/connect/separate-charges-and-transfers) to the chef's Express account on the payout date | No payout API found. Bank transfer: export a payment file, pay at the bank, mark paid |
| Chef provides | Stripe onboarding | BSB, account number, account name |
| Refund before payout | Refund; reduce the amount owed | Same |
| Refund after payout | Reverse transfer, else recover from next payout | Recover from next payout |

Schedule: weekly, market time zone (`Australia/Sydney`), payout day configurable. An order
is payable only after delivery, the customer confirmation window (24h) and maturation
(2h), as in India. Each order is paid once, enforced by a unique key on the statement line.

Consequences to accept:

- The platform bears fees, refunds and chargebacks.
- A Stripe transfer fails if the platform balance is short; it is retried, not dropped.
- Holding and passing on other people's money may need an AFSL and AUSTRAC registration
  ([overview](https://hubpay.com/guides/marketplace-payments.html), third party). **Get
  legal advice before live money.** Stripe states it does
  [not provide escrow](https://docs.stripe.com/connect/manual-payouts).

## 2. Choosing the provider

One provider is active per tenant and country. The platform operator chooses it; chefs do
not. Stripe, Tyro and Zeller are the options; an option without a finished adapter is shown
as unavailable.

| State | New payments | Refunds, webhooks for its old payments | Settings and secrets |
|---|---|---|---|
| `active` | Yes | Yes | Kept |
| `disabled` (up to 30 days) | No | Yes | Kept |
| `purged` | No | No, handle in the provider's dashboard and record it | Destroyed |

- Switching is one transaction: test the new credentials, disable the old, activate the
  new. A partial unique index allows one `active` row per tenant and country.
- Re-enabling within 30 days restores it without re-entry and clears the timer.
- After 30 days everything must be entered again. Warnings at 7 days and 1 day before.
- Purge removes credentials and provider settings only. **Payment, refund and payout
  records are kept** (tax record keeping), with non-secret provider ids.
- Purge waits, and alerts, while that provider has an open refund or an unresolved payment.
- Refunds and chargebacks can arrive months later, beyond the 30 days.

## 3. Secrets, tenancy, encryption

| Data | Stored in | Protection |
|---|---|---|
| Provider secret key, webhook secret, client secret | OpenBao `homechef/<env>/tenants/<tenant>/payments/<provider>/<mode>` | Encrypted at rest; scoped reader; write-only in admin UI, shows last 4 |
| Publishable key, location id | `payment_accounts` | Tenant-scoped |
| Chef BSB and account number | Database, KMS envelope (`piicrypto`) | Encrypted column, masked in UI, decrypted only when building a payout |
| Card numbers | Never reach us | Provider SDK or hosted fields |

- Every payment table carries `tenant_id` and every query filters on it. Orders and chefs
  have no tenant column today, so tenancy starts at the payment tables.
- Today gateway secrets use Secret Manager, with an opt-in OpenBao backend
  (`internal/appsecrets`). Tenant payment secrets go to OpenBao only.
- `piicrypto` is off unless enabled; it must be on before Australian bank details are
  stored. There is no BSB field yet.
- Purge destroys every secret version. Backups keep copies until they expire.
- Secrets never appear in logs, errors, API responses or Git. Admin changes are audited.

## 4. Our API

### Exists today

| Method and path | Use |
|---|---|
| `POST /v1/payments/order/:orderId/create` | Start a payment |
| `POST /v1/payments/order/:orderId/verify` | Client confirmation |
| `POST /v1/payments/order/:orderId/refund` | Chef or admin refund |
| `POST /v1/payments/order/:orderId/tip`, `/tip/:tipId/verify` | Tips (Cashfree) |
| `POST /api/webhooks/stripe`, `/api/webhooks/cashfree` | Provider events |
| Chef: `POST /stripe/connect`, `GET /stripe/status`, `POST /stripe/onboarding-link`, `PUT /payment-provider` | Stripe onboarding |
| Admin: `GET/PUT /payment-gateway/{stripe,cashfree}/status\|keys` | Platform keys |
| Admin: `/payouts/pending`, `/payouts/:aggType/:id/{release,withhold,reverse}`, `/payouts/batches[...]` | Holds and batches |

Chef paths are under the chef dashboard group, admin paths under admin.

### To add (existing paths keep working)

| Method and path | Use |
|---|---|
| `GET /admin/payment-providers?country=AU` | Options, state, days until purge |
| `PUT /admin/payment-providers/:provider/credentials` | Save and test credentials |
| `POST /admin/payment-providers/:provider/activate` | Switch; disables the current one |
| `POST /admin/payment-providers/:provider/disable` | Stop new payments |
| `POST /api/webhooks/payments/:provider/:accountId` | One inbox route per account |
| `PUT /chef/bank-account` (AU fields) | BSB and account number |
| `GET /admin/payouts/batches/:batchId/file` | Bank file for Tyro or Zeller |
| `POST /admin/payouts/batches/:batchId/mark-paid` | Record a manual transfer with reference |

## 5. Flows

1. **Pay.** Create the order; server computes the amount; write a `payments` row with the
   active provider; call the provider; return the client action; confirm by webhook or
   verify.
2. **Refund.** Reserve under row lock; call the payment's own provider; release only on a
   definite rejection; unknown outcomes are reconciled, never resent blindly.
3. **Webhook.** Verify, store, return 200, process from the inbox.
4. **Payout.** Weekly job builds statements; admin approves; transfer or bank file; each
   line ends `paid`, `failed` or `review_required`.
5. **Switch.** In-flight payments finish on the old provider; only new ones use the new.

## 6. Provider APIs

### Stripe

| Need | Call |
|---|---|
| Charge | `POST /v1/payment_intents` with `transfer_group` |
| Refund | `POST /v1/refunds` |
| Pay chef | `POST /v1/transfers` with `source_transaction` |
| Claw back | `POST /v1/transfers/:id/reversals` (needs enough chef balance) |
| Onboard chef | `POST /v1/accounts`, `POST /v1/account_links` |
| Events | `payment_intent.succeeded`, `payment_intent.payment_failed`, `refund.created/updated/failed`, `charge.dispute.*`, `transfer.reversed`, `account.updated` |

All writes send `Idempotency-Key`.

### Tyro Connect (Pay Online), base `https://api.tyro.com/connect`

| Need | Call |
|---|---|
| Token | `POST /oauth/token`, client id and secret, audience `https://app.connect.tyro`; 12h life; over 12 requests in 11h rejected |
| Charge | `POST /pay/requests`: `locationId`, `provider{name:TYRO,method:CARD}`, `origin.orderId`, `total{amount,currency:AUD}` |
| Read / void | `GET /pay/requests/:id`, `PATCH` with `{"action":"VOID"}` |
| Refund | `POST /pay/refunds`: `payRequestId`, `total`; `GET /pay/refunds/:id` |
| Events | `Tyro-Connect-Signature` HMAC-SHA256; ids only, re-fetch |

No idempotency key or split payment found. Unconfirmed: token host and content type,
signature encoding, sandbox. Web uses `tyro.js`; React Native SDK exists.
Docs: [pay online](https://docs.connect.tyro.com/docs/online-payments/pay-online/overview),
[auth](https://docs.connect.tyro.com/docs/getting-started/authentication/client-credentials),
[webhooks](https://docs.connect.tyro.com/docs/getting-started/notification-events/webhooks).

### Zeller

**Not documented here.** Its reference needs a free
[developer account](https://developer.myzeller.com/). Public material lists Online
Payments, Terminal and Tap to Pay APIs and web and mobile SDKs, but no endpoints, auth,
refunds, webhooks or idempotency. No adapter can be designed until we have them.

### Square (under evaluation, not yet one of the options)

| Point | Finding |
|---|---|
| Australia | Supported |
| Split at payment | Yes: seller connects by OAuth, charge made with their token and `app_fee_money` ([fees](https://developer.squareup.com/docs/payments-api/take-payments-and-collect-fees)) |
| Money goes to | The chef's own Square account at payment time |
| Platform collects and pays later | **Not allowed**: [AU payment terms](https://squareup.com/au/en/legal/general/payment) bar acting as a payment facilitator or moving funds for third parties |
| Idempotency, refunds, webhooks | Not yet checked |

### Collecting for chefs: what merchant terms allow

| Provider | One platform account collects, pays chefs later | Source |
|---|---|---|
| Stripe | Supported through Connect | [Separate charges and transfers](https://docs.stripe.com/connect/separate-charges-and-transfers) |
| Square | Not allowed | [AU payment terms](https://squareup.com/au/en/legal/general/payment) |
| Zeller | Not allowed: cl. 4.3(d) no transactions for a third party, 4.3(e) no acting as payment facilitator | [AU terms](https://www.myzeller.com/au/terms) |
| Tyro | Appears not allowed: no services "for or on behalf of any third party" | [Help article](https://help.tyro.com/s/article/How-to-process-a-refund-or-void-a-transaction-on-a-Tyro-EFTPOS-machine) quoting the terms; current terms not verified |

With Square, Zeller or Tyro, each chef would need their own merchant account and be paid
directly. **This overrides the Tyro and Zeller column in section 1** unless the provider
agrees otherwise in writing. Whether Tyro Connect or a Zeller partner programme offers a
platform arrangement is unconfirmed; ask them.

## 7. Decided 2026-12-24: Stripe and Square

Tyro and Zeller are deferred. This section wins over earlier sections that name them.
One provider is active at a time; the 30-day rule in section 2 applies to both.

### Fees, as coded today

| Fee | Default | Paid by | Setting |
|---|---|---|---|
| Commission on item revenue | 2.5% in Australia (6% elsewhere) | Chef | `payout.commission_rate.aud` |
| Platform fee on subtotal | 2.99% in Australia (4.99% elsewhere) | Customer | `pricing.platform_fee_percent.aud` |
| Delivery fee, driver tip | As quoted | Customer | Kept by platform unless the chef delivers |

Stripe already sends `application_fee_amount` = order total less the chef's net. Square
uses the same figure as `app_fee_money`. No new fee is introduced.

### The two providers differ

| | Stripe | Square |
|---|---|---|
| Chef is paid | Weekly by the platform (proposed; today at payment) | At payment, into the chef's Square account |
| Platform keeps its share | Retains it before transferring | `app_fee_money` |
| Chef onboarding | Stripe Connect | Square account, connected by OAuth |
| Refund after payment | Platform refunds, recovers from chef | Refund with `app_fee_money` to return our share ([Beta field](https://developer.squareup.com/reference/square/refunds-api/refund-payment)) |

### Square APIs to use

| Need | Call |
|---|---|
| Connect chef | OAuth code flow; access token 30 days, [refresh it](https://developer.squareup.com/docs/oauth-api/overview); handle `oauth.authorization.revoked` |
| Charge | `POST /v2/payments` with the chef's token, `idempotency_key`, `app_fee_money` |
| Refund | `POST /v2/refunds` with `idempotency_key` |
| Events | [`x-square-hmacsha256-signature`](https://developer.squareup.com/docs/webhooks/step3validate): HMAC-SHA256 over notification URL plus raw body |
| Card entry | Web Payments SDK, mobile In-App SDK; AU availability of each to confirm |

Chef tokens are secrets: OpenBao, per tenant and chef, destroyed with the provider.

### Limits to design for

- Application fee cap: 90% of the total from AUD 8, 60% below
  ([fees](https://developer.squareup.com/docs/payments-api/take-payments-and-collect-fees)).
  Our share includes delivery and tip, so small delivery orders can exceed it: check
  before charging.
- Platform and every chef need approved Australian Square accounts.
- Drivers: our share arrives in the platform's Square account, but driver payouts run on
  Stripe transfers today. A Square order needs another way to pay the driver.
- Switching provider means every chef must onboard on the new one before taking orders.

### Build order

1. Fix current Stripe safety gaps (ADR section 3).
2. Payment tables, adapter interface, Stripe adapter.
3. Provider selection, secrets, 30-day lifecycle.
4. Weekly chef payouts on Stripe.
5. Square adapter and chef connection, after confirming the driver payout route.

## 8. Open questions

1. Stripe: confirm weekly collect-and-pay (replaces today's pay-at-payment), and the day.
2. Square: how drivers are paid, or whether Square is limited to pickup and chef delivery.
3. Is the provider chooser the platform operator, as assumed?
4. Legal advice on holding chef money (Stripe weekly model).
