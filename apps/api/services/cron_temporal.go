package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	apitemporal "github.com/homechef/api/temporal"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/workflow"
)

// cronJob is one registered scheduled job: a stable name, how often it runs, and
// the run-once work (the existing in-process scan). When Temporal is enabled
// these become durable Temporal Schedules (exactly-once, leader-elected, no
// missed windows); otherwise the legacy in-process tickers run (StartCronJobs).
type cronJob struct {
	name     string
	interval time.Duration
	run      func(context.Context)
	ticker   func(context.Context) // legacy in-process fallback
}

var retiredCronJobs = map[string]string{
	"meal-plan-hold-reconcile": "escrow day-transfer layer removed in #1106",
}

func cronJobs() []cronJob {
	return []cronJob{
		{"driver-stripe-payout", driverStripePayoutInterval, runDriverStripePayoutScan, StartDriverStripePayoutCron},
		{"weekly-statement", statementCronInterval, runWeeklyStatementScan, StartWeeklyStatementCron},
		// #927: settle orders whose payout was still held when their statement week
		// closed. Registered next to the statement cron it compensates for.
		{"statement-catchup", statementCatchupInterval, runStatementCatchupScan, StartStatementCatchupCron},
		{"reconciliation", reconciliationInterval, runReconciliationScan, StartReconciliationCron},
		{"fssai-reminder", fssaiReminderInterval, runFSSAIReminderScan, StartFSSAIReminderCron},
		{"availability-resume", availabilityResumeInterval, runAvailabilityResumeScan, StartAvailabilityResumeCron},
		// #704 — refresh the pump price the delivery fuel surge is computed from.
		{"fuel-price", fuelRefreshInterval, runFuelPriceRefresh, StartFuelPriceCron},
		// Schedule-driven auto open/close: flip AcceptingOrders to match the chef's
		// operating hours for opted-in kitchens (AutoScheduleEnabled).
		{"kitchen-schedule", kitchenScheduleInterval, runKitchenScheduleScan, StartKitchenScheduleCron},
		{"audit-retention", auditRetentionInterval, runAuditRetentionScan, StartAuditRetentionCron},
		{"meal-plan-sweep", mealPlanSweepInterval, runMealPlanSweep, StartMealPlanCron},
		// The chef's refund clock: a cancellation the kitchen never priced resolves at 100%
		// rather than holding the customer's money indefinitely. Money path — registered
		// here so it runs under Schedules and as a ticker alike.
		{"meal-plan-refund-deadline", refundDeadlineSweepInterval, runMealPlanRefundDeadlineSweep, StartMealPlanRefundDeadlineCron},
		{"meal-plan-fulfillment", mealPlanFulfillmentInterval, runMealPlanFulfillment, StartMealPlanFulfillmentCron},
		{"group-order-sweep", groupOrderSweepInterval, runGroupOrderSweep, StartGroupOrderCron},
		// #1029 — finish chef payout onboarding the save path only starts. Nothing
		// retried a failed Easy Split registration or re-read one still verifying,
		// so a chef could sit un-payable (and un-tippable) forever.
		{"easy-split-reconcile", easySplitReconcileInterval, runEasySplitReconcile, StartEasySplitReconcileCron},
		{"winback-scan", winbackScanInterval, runWinbackScan, StartWinbackCron},
		{"meal-sub-orders", mealSubOrderScanInterval, runMealSubscriptionDailyOrders, StartMealSubscriptionOrderCron},
		{"campaign-dispatch", campaignDispatchInterval, runCampaignDispatch, StartCampaignCron},
		{"stale-order", staleOrderInterval, runStaleOrderScan, StartStaleOrderCron},
		// #872 step 2 — settles the captured-but-unconfirmed orders step 1's
		// stale-order gateway gate now finds and leaves pending forever (the
		// settle core lives in this package, which step 1's cron already runs
		// in, so this is registered right after it).
		{"order-payment-reconcile", orderPaymentReconcileInterval, runOrderPaymentReconcileScan, StartOrderPaymentReconcileCron},
		// #694 — void + refund paid orders the chef never accepted before their
		// kitchen closed. Registered here so it runs under Temporal Schedules where
		// they drive the crons, and as an in-process ticker where they do not: the
		// money hole must not depend on which mode we are in.
		{"unaccepted-order", unacceptedOrderInterval, runUnacceptedOrderScan, StartUnacceptedOrderCron},
		// #694 — the pre-close nudge: remind a chef of an order they have not
		// accepted, before the void sweep cancels it. Same durable/ticker duality.
		{"accept-reminder", acceptReminderInterval, runAcceptReminderScan, StartAcceptReminderCron},
		// The other half of #694: an order the chef ACCEPTED and abandoned. Nudges both
		// sides, then refunds the customer in full — also a money path, so same duality.
		{"stuck-order", stuckOrderSweepInterval, runStuckOrderSweep, StartStuckOrderCron},
		{"payout-auto-confirm", payoutAutoConfirmInterval, runPayoutAutoConfirmScan, StartPayoutAutoConfirmCron},
		{"payout-reconcile", payoutReconcileInterval, runPayoutReconcileScan, StartPayoutReconcileCron},
		// Cashfree Payouts disbursement status. NOT a backstop — webhooks are not
		// in use and the rail is asynchronous, so this is the only path from an
		// in-flight transfer to a paid statement. If it stops, nothing errors:
		// money still leaves correctly, but every statement stays "pending"
		// forever. See payout_status_cron.go.
		{"payout-status", payoutStatusInterval, runPayoutStatusScan, StartPayoutStatusCron},
		{"cancellation-sweep", cancellationSweepInterval, runCancellationSweep, StartCancellationCron},
		// #741 — release matured, unblocked order payouts. Gated by
		// payout.sweep_enabled, which ships off.
		{"payout-release", payoutReleaseInterval, runPayoutReleaseSweep, StartPayoutReleaseCron},
		// Tiffin per-day auto-release: pay the chef ~2 days after each delivered
		// meal-plan day (24h customer-confirm window + 24h maturation). Gated by
		// payout.mealplan_auto_release_enabled (opt-OUT, default on).
		{"meal-plan-release", mealPlanReleaseInterval, runMealPlanDayReleaseScan, StartMealPlanDayReleaseCron},
		// Tiffin chef cook-reminders: night-before (20:00 IST → tomorrow) and
		// morning-of (07:00 IST → today) pushes of how many meals to cook.
		{"meal-plan-reminder", mealPlanReminderInterval, runMealPlanChefReminderScan, StartMealPlanReminderCron},
		// Tiffin advance-payment reconcile (#395·3): confirm a captured advance whose
		// client verify AND payment.captured webhook were both lost — money taken, plan
		// stuck awaiting_customer. Belt-and-suspenders behind those two durable paths.
		{"meal-plan-advance-reconcile", mealPlanAdvanceReconcileInterval, runMealPlanAdvanceReconcileScan, StartMealPlanAdvanceReconcileCron},
		// Wallet→ledger shadow reconcile (docs/wallet-ledger-plan.md): assert the
		// double-entry ledger balance == the legacy float balance per wallet. No-op
		// unless LEDGER_SHADOW_ENABLED. Drift is surfaced, never auto-corrected.
		{"ledger-reconcile", ledgerReconcileInterval, runLedgerReconcileScan, StartLedgerReconcileCron},
		// Account erasure: hard-delete accounts whose 180-day restore window has
		// elapsed, after archiving their PII-stripped financial record. Without
		// this the retention promise is only half kept — data hidden, never erased.
		{"account-purge", accountPurgeInterval, runAccountPurgeScan, StartAccountPurgeCron},
		// Chef document deadline (#onboarding): warn at day 25, withdraw the
		// pending application at day 30 if the required documents never arrived.
		{"docs-deadline", docsDeadlineInterval, runDocsDeadlineScan, StartDocsDeadlineCron},
		{"loyalty-expiry", loyaltyExpiryInterval, runLoyaltyExpiryScan, StartLoyaltyExpiryCron},
	}
}

// CronJobActivity runs one registered scheduled job by name. Registered on the
// cron worker (cmd/worker) so Temporal Schedules can trigger it.
func CronJobActivity(ctx context.Context, name string) error {
	for _, j := range cronJobs() {
		if j.name == name {
			j.run(ctx)
			return nil
		}
	}
	if reason, retired := retiredCronJobs[name]; retired {
		log.Printf("Cron: retired job %q acknowledged: %s", name, reason)
		return nil
	}
	return fmt.Errorf("cron: unknown job %q", name)
}

// CronJobWorkflow is the thin workflow a Schedule triggers; it just runs the job
// activity (with retry until its timeout).
func CronJobWorkflow(ctx workflow.Context, name string) error {
	ctx = apitemporal.Activities(ctx, 30*time.Minute)
	return workflow.ExecuteActivity(ctx, CronJobActivity, name).Get(ctx, nil)
}

// RegisterCronWorker wires the cron workflow + activity onto a worker spec.
func RegisterCronWorker() apitemporal.WorkerSpec {
	return apitemporal.Queue(apitemporal.TaskQueueCron).
		Workflows(CronJobWorkflow).
		Activities(CronJobActivity)
}

// StartCronJobs starts the platform's scheduled jobs. When Temporal is enabled
// it creates idempotent Schedules; otherwise it starts the legacy in-process
// tickers so behaviour is unchanged until the cluster (#119) exists.
func StartCronJobs(ctx context.Context) {
	if temporalRT == nil {
		log.Println("Cron: Temporal disabled — using in-process tickers")
		startTickers(ctx)
		return
	}
	if err := ensureSchedules(ctx); err != nil {
		log.Printf("Cron: Temporal schedule setup failed (%v) — falling back to in-process tickers", err)
		startTickers(ctx)
		return
	}
	if err := pauseRetiredCronSchedules(ctx, temporalRT.Client().ScheduleClient()); err != nil {
		log.Printf("Cron: retired schedule cleanup failed: %v", err)
	}
	log.Println("Cron: running via Temporal Schedules (exactly-once)")
}

func startTickers(ctx context.Context) {
	for _, j := range cronJobs() {
		j.ticker(ctx)
	}
}

// ensureSchedules creates a Temporal Schedule per job (idempotent: an existing
// schedule is left as-is). Schedules persist on the server across restarts.
func ensureSchedules(ctx context.Context) error {
	sc := temporalRT.Client().ScheduleClient()
	for _, j := range cronJobs() {
		_, err := sc.Create(ctx, client.ScheduleOptions{
			ID: "homechef-cron-" + j.name,
			Spec: client.ScheduleSpec{
				Intervals: []client.ScheduleIntervalSpec{{Every: j.interval}},
			},
			Action: &client.ScheduleWorkflowAction{
				ID:        "homechef:cron:" + j.name,
				Workflow:  CronJobWorkflow,
				Args:      []interface{}{j.name},
				TaskQueue: apitemporal.TaskQueueCron,
			},
		})
		// Create returns an error if the schedule already exists — expected on
		// every boot after the first, so log and continue rather than fail.
		if err != nil {
			log.Printf("Cron: schedule %q already present or not created: %v", j.name, err)
		}
	}
	return nil
}

func pauseRetiredCronSchedules(ctx context.Context, schedules client.ScheduleClient) error {
	for name, reason := range retiredCronJobs {
		id := "homechef-cron-" + name
		err := schedules.GetHandle(ctx, id).Pause(ctx, client.SchedulePauseOptions{
			Note: "retired: " + reason,
		})
		if err == nil {
			continue
		}
		var notFound *serviceerror.NotFound
		if errors.As(err, &notFound) {
			continue
		}
		return fmt.Errorf("pause retired cron schedule %q: %w", id, err)
	}
	return nil
}
