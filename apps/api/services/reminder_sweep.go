package services

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

const (
	reminderSweepInterval = time.Minute
	reminderSweepBatch    = 500
	// Older orders are never reminded, so a first deploy cannot message history.
	reminderLookback = 24 * time.Hour
)

// claimAndSend runs send once per (subject, kind, attempt); a failed send is retried.
func claimAndSend(db *gorm.DB, subject, kind string, attempt int, send func() error) {
	claim := models.ReminderClaim{SubjectID: subject, Kind: kind, Attempt: attempt}
	res := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&claim)
	if res.Error != nil {
		log.Printf("reminders: claim %s %s: %v", kind, subject, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}
	if err := send(); err != nil {
		log.Printf("reminders: send %s %s: %v", kind, subject, err)
		CaptureBackgroundError(err)
		if delErr := db.Delete(&claim).Error; delErr != nil {
			log.Printf("reminders: release %s %s: %v", kind, subject, delErr)
		}
	}
}

func sweepConfirmReminders(ctx context.Context, db *gorm.DB, now time.Time) {
	if !GetPlatformPolicy().ConfirmReceiptFlowEnabled {
		return
	}
	interval := time.Duration(ConfirmReminderIntervalMinutes(db)) * time.Minute
	max := ConfirmReminderMaxCount(db)

	var orders []models.Order
	if err := db.WithContext(ctx).Select("id", "delivered_at").
		Where("payout_hold_status = ? AND customer_confirmed_at IS NULL AND delivered_at BETWEEN ? AND ?",
			models.PayoutHoldAwaitingConfirmation, now.Add(-reminderLookback), now.Add(-interval)).
		Order("delivered_at DESC").Limit(reminderSweepBatch).Find(&orders).Error; err != nil {
		log.Printf("reminders: confirm query: %v", err)
		return
	}
	for _, o := range orders {
		attempt := min(int(now.Sub(*o.DeliveredAt)/interval), max)
		claimAndSend(db, o.ID.String(), "confirm_receipt", attempt, func() error {
			_, err := SendConfirmReceiptReminder(db, o.ID, attempt)
			return err
		})
	}
}

// AnnouncePickupReady sends the ready-to-collect notice once per order.
func AnnouncePickupReady(db *gorm.DB, orderID uuid.UUID) error {
	if !GetPlatformPolicy().PickupReadyFlowEnabled {
		return nil
	}
	var err error
	claimAndSend(db, orderID.String(), "pickup_ready", 0, func() error {
		err = NotifyOrderReadyForPickup(db, orderID)
		return err
	})
	return err
}

func sweepPickupReminders(ctx context.Context, db *gorm.DB, now time.Time) {
	if !GetPlatformPolicy().PickupReadyFlowEnabled {
		return
	}
	interval := time.Duration(PickupReminderIntervalMinutes(db)) * time.Minute
	max := PickupReminderMaxCount(db)

	var orders []models.Order
	if err := db.WithContext(ctx).Select("id", "prepared_at").
		Where("fulfillment_type = ? AND status = ? AND prepared_at BETWEEN ? AND ?",
			models.FulfillmentPickup, models.OrderStatusReady, now.Add(-reminderLookback), now.Add(-interval)).
		Order("prepared_at DESC").Limit(reminderSweepBatch).Find(&orders).Error; err != nil {
		log.Printf("reminders: pickup query: %v", err)
		return
	}
	for _, o := range orders {
		due := int(now.Sub(*o.PreparedAt) / interval)
		if due > max {
			claimAndSend(db, o.ID.String(), "pickup_uncollected", 0, func() error {
				_, err := EscalateUncollectedPickup(db, o.ID)
				return err
			})
			continue
		}
		claimAndSend(db, o.ID.String(), "pickup_reminder", due, func() error {
			_, err := SendPickupReminder(db, o.ID, due)
			return err
		})
	}
}

func runReminderSweep(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("reminders: panic recovered: %v", r)
		}
	}()
	now := time.Now()
	if err := SweepKitchenReviews(database.DB.WithContext(ctx), now); err != nil {
		log.Print("kitchen review reminder sweep failed")
	}
	sweepConfirmReminders(ctx, database.DB, now)
	sweepPickupReminders(ctx, database.DB, now)
	sweepSupportQueue(ctx, database.DB, now)
	sweepFssaiSLA(ctx, database.DB, now)
}

// StartReminderSweepCron is the in-process fallback for the reminder-sweep job.
func StartReminderSweepCron(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(reminderSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runReminderSweep(ctx)
			}
		}
	}()
}
