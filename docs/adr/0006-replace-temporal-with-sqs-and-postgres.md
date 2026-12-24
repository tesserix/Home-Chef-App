# ADR-0006: Replace Temporal with SQS and Postgres state

## Status

Accepted, 2026-12-24.

## Context

HomeChef moved to AWS and the GKE deployment is retired. AWS production never ran a
Temporal server or worker, so it already relied on the in-process fallbacks.

## Decision

- Schedules: EventBridge Scheduler sends to SQS (dead-letter queue); the API runs the job.
- Timers and reminders: a one-minute `reminder-sweep` job over Postgres, with
  `reminder_claims` for send-once and `sla_timers` for support and FSSAI deadlines.
- Events: the transactional outbox and JetStream consumers.
- Retries of money calls: persisted command state and provider idempotency keys.

Not chosen: self-hosted or managed Temporal (another service to run or buy, for
flows that are short and already idempotent) and Step Functions (puts business state
outside the database that owns the money).

## Consequences

| Former workflow | Now |
|---|---|
| Notifications | Outbox consumers and inline sends |
| Delivery dispatch | `EnqueueDeliveryDispatch` after commit |
| Order saga, payment resolution | Inline handlers and reconcile/sweep jobs |
| Confirm and pickup reminders, support and FSSAI SLAs | `reminder-sweep` |
| Auto-confirm | Existing daily-window job: 24 h instead of about 40 minutes |
| Deferred refund | `RetryDeferredCancelRefunds` job |
| Chef onboarding | Inline idempotent activation; a crash mid-approval needs a re-approve |
| Wallet payment, admin MFA reset | Removed: off by default, or had no caller |

- Reminder timing is accurate to about a minute.
- Delivery dispatch runs in a goroutine, so a restart can drop it.
- Revisit Step Functions if a flow needs long multi-step compensation.
