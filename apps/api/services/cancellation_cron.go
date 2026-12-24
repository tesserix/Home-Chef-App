package services

// cancellation_cron.go retries cancellation refunds and resolves vendor timeouts (#475).

import (
	"context"
	"log"
	"time"
)

const cancellationSweepInterval = 2 * time.Minute

// runCancellationSweep retries owed-but-unexecuted refunds and times out stuck
// vendor requests. Idempotent + panic-guarded so one bad row never stops the sweep.
func runCancellationSweep(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("cancellation-sweep: panic recovered: %v", r)
		}
	}()
	_ = ctx
	SweepCancellationRefunds()
	SweepCancellationTimeouts(time.Now())
	// #947: credit the chef the share they retained on a settled cancellation.
	// Runs AFTER the refund sweep so a refund executed in this same pass is
	// already committed and its entitlement is raised without waiting a cycle.
	SweepCancellationChefEntitlements()
}

// StartCancellationCron is the in-process ticker.
func StartCancellationCron(ctx context.Context) {
	go func() {
		runCancellationSweep(ctx)
		ticker := time.NewTicker(cancellationSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				log.Println("cancellation-sweep: shutting down on ctx cancel")
				return
			case <-ticker.C:
				runCancellationSweep(ctx)
			}
		}
	}()
	log.Println("cancellation-sweep: cron started (interval=2m)")
}
