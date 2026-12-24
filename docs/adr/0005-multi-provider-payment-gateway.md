# ADR 0005: Multi-provider payment gateway, Australia first

Status: **Proposed**, not yet agreed. Date: 2026-12-24.

## 1. Goal

One payment layer that Stripe, Tyro and Zeller plug into through adapters, with consistent
payments, refunds, live status and recovery. Australia first; other countries where a
provider actually operates.

Invariants that are never traded away:

1. A customer is charged at most once per thing bought.
2. A refund is sent at most once, and never exceeds what was captured.
3. Our records never claim money moved, or did not move, without provider evidence.
4. A payment or refund stays with the provider and account that created it.

## 2. How payments work today

| Flow | Providers that work | Where |
|---|---|---|
| On-demand order | Cashfree, Stripe (AU/NZ), wallet, loyalty | `handlers/payment.go` |
| Tips | Cashfree | `handlers/tips.go` |
| Meal plan (advance, escrow) | Cashfree | `services/meal_plan_escrow.go`, `handlers/meal_plan.go` |
| Group order shares | Cashfree | `handlers/group_order.go` |
| Catering | Cashfree | `handlers/catering.go` |
| Chef subscription | Cashfree preferred | `services/billing.go` |
| Chef payout | Cashfree Easy Split / Payouts; Stripe destination charge | `services/payout_*.go` |
| Driver payout | Stripe transfer (AU/NZ), Cashfree | `services/driver_stripe_payout.go` |

Meal plans, group orders, catering and tips cannot be paid in Australia today.

What already works well and is kept: the order-level provider stamp, row-locked refund
reservation (`services/refundreserve`), the `refund_transactions` ledger, stable Stripe
idempotency keys, the event outbox, webhook dedup (`processed_events`), and the driver
payout's stop-and-review after 23 hours.

## 3. Gaps

### Money safety (worth fixing whatever else is decided)

Status, 2026-12-24: G1, G3, G4 and G5 are fixed for Stripe. G2 is partly fixed: failures return 500, with no durable inbox yet.

| # | Gap | Effect |
|---|---|---|
| G1 | A refund that errors, including a timeout, releases its reservation (`handlers/payment.go`, `orderrefund/coordinator.go`) | The provider may have refunded while we show it available again. A stable key limits this on Stripe for about 24h; a provider without idempotency keys can refund twice |
| G2 | The Stripe webhook has no durable inbox or event dedup, and some branches return 200 after a database error | Events can be lost permanently |
| G3 | `refunded_at` is stamped regardless of refund status | A pending or failed refund looks completed |
| G4 | `refund.created`, `refund.failed` and `charge.dispute.*` are not handled | Failed refunds and chargebacks go unnoticed |
| G5 | The payment reconcile sweep skips Stripe | A lost webhook plus a failed client verify leaves a paid order unpaid |

### Structure

- Provider `switch` statements are repeated; `InitiateRefund` duplicates `gateway_refund.go`.
- Provider references are columns per table (`stripe_payment_intent_id`, `gateway_order_id`).
- `orderrefund` writes `CurrencyCode: "INR"` on every ledger row.
- Stripe application fee is `total - ChefNetPayoutFor(order)`, which follows Indian
  commission and tax rules. It needs checking for AU.
- Wallet and loyalty are refused on Stripe orders.

## 4. Providers: what is actually available

| | Stripe | Tyro (Connect Pay Online) | Zeller |
|---|---|---|---|
| API docs | Public | Public | Behind a developer account |
| Split to a seller | Yes (Connect) | None found | None found |
| Idempotency key | Yes | None documented | Unknown |
| Refunds | Full, partial | Full, partial | Unknown |
| Webhooks | Signed | Signed, ids only | Unknown |
| Currencies / countries | Many, verify per country | AUD only; NZ acquiring unconfirmed | Appears AU only |
| Ready to build | Yes | Partly: sandbox, token URL and signature encoding unconfirmed | No |

"None found" means not in the public material read, not proof of absence.

### Decided direction

Providers are Stripe and Square; Tyro and Zeller are deferred (their merchant terms bar
collecting for third parties). Where this ADR names them, section 7 of the payments
document applies.

The platform collects and pays chefs on a schedule, as in India, with one active provider
per tenant and country. A disabled provider's credentials are destroyed after 30 days.
Money flow, the switching lifecycle, secrets and APIs are in
[Australia payments](../payments/australia-payments.md), which wins where this ADR differs.

On Stripe this replaces destination charges with separate charges and transfers. Holding
chef money needs legal advice before live use.

## 5. Design

### 5.1 Shape

A package inside the existing API. No new service, queue or database. The port and
adapters import nothing from Home Chef, so they can move to a shared library when a second
product needs them.

```mermaid
flowchart LR
  C[Web / mobile] --> API[Payment endpoints]
  API --> S[Payment service<br/>state machine, routing]
  S --> P{{Gateway port}}
  P --> ST[Stripe]
  P --> TY[Tyro]
  P --> ZE[Zeller]
  P --> CF[Cashfree]
  S --> DB[(Postgres<br/>payments, refunds, inbox, outbox)]
  H[Provider webhooks] --> IN[Verify, store, ack] --> DB
  W[Sweeper] --> DB
  W --> P
  DB --> N[NATS per-user subject] --> WS[/ws/notifications/] --> C
```

### 5.2 Port

`CreatePayment`, `GetPayment`, `CancelPayment`, `Refund`, `GetRefund`, `ParseWebhook`,
`Capabilities`.

- Capabilities: marketplace split, idempotent create/refund, partial refund, lookup by our
  reference, currencies. The service branches on capabilities, never on provider name.
- Create returns a typed client action (Stripe sheet, Tyro.js secret, redirect, Cashfree
  session) so clients render by action type.
- Adapters translate statuses and errors into ours. They never retry and never touch the
  database. A transport error, timeout or 5xx on a write returns `ErrOutcomeUnknown`.
- One shared contract test suite runs against every adapter.

### 5.3 Routing

`(tenant, country)` has one active provider, used at creation only, then stamped on the
payment and immutable. No automatic fallback to another provider after a failure: that is
how customers get charged twice. 

### 5.4 Data

DDL goes through AutoMigrate and `postMigrate`, additive only.

| Table | Purpose | Key constraints |
|---|---|---|
| `payment_accounts` | Platform or chef account: provider, country, mode, secret **reference**, readiness | unique (owner, provider, mode) |
| `payments` | One per attempt: subject (type, id), provider, account, amount in minor units, currency, fee, status, provider id, `next_check_at` | one non-terminal per subject; unique (provider, account, provider id) |
| `refund_transactions` (extend) | Add payment id, account, `unknown` status, real currency | unique idempotency key; one in flight per payment |
| `payment_webhook_events` | Inbox: provider, account, event id, verified payload fields, attempts, state | unique (provider, account, event id) |

`subject` is how one layer serves orders, tips, meal plans, group shares and catering.
Existing order columns stay and are written alongside until readers have moved.

### 5.5 States

Payment: `created > requires_action > processing > succeeded | failed | cancelled`,
plus `unknown`. Refunded amount and disputes are tracked separately from status.

Refund: `requested > pending > succeeded | failed`, plus `unknown` and `review_required`.

Transitions are guarded updates. A late or out-of-order event never moves a terminal
state backwards.

### 5.6 Flows

**Pay.** Commit the `payments` row first, then call the provider outside any transaction,
then store the result. The client's verify call and the webhook both end in the same
"apply provider state" function, so either can arrive first or twice.

**Webhook.** Verify signature, insert into the inbox, return 200. A worker claims rows
with `FOR UPDATE SKIP LOCKED`, re-fetches the object from the provider, and applies state
and outbox event in one transaction. Failures back off and alert.

**Refund.** Reserve under row lock and write the ledger row in one commit, then call the
provider. Release the reservation **only on a definite rejection**. Unknown keeps it
reserved until reconciled.

**Sweeper.** Re-checks everything non-terminal or unknown.

| Unknown outcome | Stripe | Tyro |
|---|---|---|
| Create payment | Retry same key | Abandon the orphan; the customer never got its secret, so it cannot be paid. Create anew |
| Refund | Retry same key inside 23h, then look it up | Never resend. Read the payment; if inconclusive, `review_required` for a person |

### 5.7 Live status

State change writes an outbox event, which is published to the customer's and chef's
existing notification socket. The message only says "this changed"; the client refetches.
Polling stays as the fallback, so a dropped message costs delay, not correctness.

### 5.8 Security

- Card data goes only to provider SDKs or hosted fields.
- Platform keys and per-chef credentials live in OpenBao under `homechef-*`, separate per
  environment; the database holds references only.
- Amount and currency are computed server-side; clients send intent.
- Refunds keep chef/admin authorisation, scoped to the order, with actor recorded.
- Signature check on raw bytes, size limit, per-account secret, test/live mismatch refused.
- Client secrets and Tyro pay secrets are never logged or stored.
- Tyro tokens are cached per account and shared across replicas, under its rate limit.

### 5.9 Failure behaviour

| Failure | Result |
|---|---|
| Provider down | Checkout for that provider says unavailable; other countries unaffected |
| Database down on webhook | Non-200, provider redelivers |
| NATS down | Outbox holds events; clients poll |
| Crash after provider call | Row is non-terminal; sweeper resolves it |
| Kill switch needed | Per provider and country: stops new payments; refunds and webhooks keep working |

Alerts: any `unknown` or `review_required` older than 15 minutes, inbox backlog age,
signature failures, daily reconciliation mismatch against the provider.

### 5.10 Australia notes

- Card surcharging ends from 1 October 2026 under the
  [RBA decision](https://rba.gov.au/media-releases/2026/mr-26-10.html). None was found in
  the Go code; do not add one.
- With destination charges the platform generally carries refund and dispute liability.
- GST on food, delivery and platform fee needs an accountant's confirmation.

## 6. Delivery and open questions

See sections 7 and 8 of [Australia payments](../payments/australia-payments.md). Each phase
ships alone, behind a flag, test-first. Cashfree moves behind the port last, with separate
approval and no behaviour change in India.

## 7. Not in scope

In-person terminals, stored cards, subscriptions rework, a separate payment microservice,
and moving historical payments between providers.

## Sources

[Tyro Pay Online](https://docs.connect.tyro.com/docs/online-payments/pay-online/overview),
[Tyro refund and void](https://docs.connect.tyro.com/app/apis/pay/refund-and-void),
[Tyro webhooks](https://docs.connect.tyro.com/docs/getting-started/notification-events/webhooks),
[Zeller developer suite](https://www.myzeller.com/au/developer-suite).
