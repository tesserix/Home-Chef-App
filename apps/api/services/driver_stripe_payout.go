package services

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const driverStripePayoutInterval = 5 * time.Minute

type driverStripeTransfer interface {
	CreateTransfer(*StripeTransferRequest) (*StripeTransfer, error)
}

func processDriverStripePayout(ctx context.Context, db *gorm.DB, id uuid.UUID, gateway driverStripeTransfer, now time.Time) error {
	// Commit the attempt before contacting Stripe: a process death cannot lose its replay window.
	var row models.DriverStripePayout
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "delivery_id=?", id).Error; err != nil {
			return err
		}
		if row.Status != "pending" {
			return nil
		}
		if row.FirstAttemptAt != nil && now.Sub(*row.FirstAttemptAt) >= 23*time.Hour {
			row.Status = "review_required"
			return tx.Model(&row).Update("status", row.Status).Error
		}
		if row.FirstAttemptAt == nil {
			row.FirstAttemptAt = &now
		}
		row.Attempts++
		return tx.Model(&row).Updates(map[string]any{"first_attempt_at": row.FirstAttemptAt, "attempts": row.Attempts}).Error
	})
	if err != nil || row.Status != "pending" {
		return err
	}
	if row.Amount <= 0 || row.Destination == "" || (row.Currency != "aud" && row.Currency != "nzd") {
		return fmt.Errorf("invalid saved courier transfer")
	}
	transfer, err := gateway.CreateTransfer(&StripeTransferRequest{Amount: row.Amount, Currency: row.Currency, Destination: row.Destination, TransferGroup: "order_" + row.OrderID.String(), IdempotencyKey: "fe3dr-driver-" + row.DeliveryID.String(), Metadata: map[string]string{"delivery_id": row.DeliveryID.String(), "order_id": row.OrderID.String()}})
	if err != nil {
		return fmt.Errorf("courier transfer unavailable: %w", err)
	}
	if transfer.ID == "" || transfer.Amount != row.Amount || transfer.Currency != row.Currency || transfer.Destination != row.Destination {
		return fmt.Errorf("courier transfer response mismatch")
	}
	return db.WithContext(ctx).Model(&models.DriverStripePayout{}).Where("delivery_id=? AND status='pending'", id).Updates(map[string]any{"status": "paid", "transfer_id": transfer.ID}).Error
}

const driverStripePayoutCutoverKey = "payouts.driver_stripe_cutover_utc"

func driverStripePayoutCutover(db *gorm.DB) (time.Time, bool) {
	var setting models.PlatformSettings
	if err := db.Where("key=?", driverStripePayoutCutoverKey).First(&setting).Error; err != nil {
		return time.Time{}, false
	}
	instant, err := time.Parse(time.RFC3339Nano, setting.Value)
	return instant.UTC(), err == nil && !instant.IsZero()
}

func queueDriverStripePayouts(db *gorm.DB, cutover time.Time) error {
	if cutover.IsZero() {
		return fmt.Errorf("courier payout cutover is required")
	}
	// Delivery is the durable source: a restart between delivery and queueing is recovered here.
	var candidates []struct {
		DeliveryID                  uuid.UUID
		OrderID                     uuid.UUID
		Amount                      float64
		Currency, Destination, Mode string
	}
	err := db.Raw(`SELECT d.id AS delivery_id,o.id AS order_id,d.total_payout AS amount,lower(o.currency) AS currency,
 p.stripe_account_id AS destination,o.mode FROM deliveries d JOIN orders o ON o.id=d.order_id
 JOIN delivery_partners p ON p.id=d.delivery_partner_id
 LEFT JOIN driver_stripe_payouts q ON q.delivery_id=d.id
 WHERE d.status='delivered' AND o.payment_provider='stripe' AND o.payment_status='completed'
 AND COALESCE(o.stripe_direct_account,'')='' AND lower(o.currency) IN ('aud','nzd') AND p.stripe_account_id<>'' AND p.stripe_payouts_enabled=true
 AND ((o.currency='AUD' AND p.payout_country='AU') OR (o.currency='NZD' AND p.payout_country='NZ'))
 AND d.delivered_at >= ? AND q.delivery_id IS NULL ORDER BY d.delivered_at LIMIT 100`, cutover).Scan(&candidates).Error
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if candidate.Amount <= 0 {
			continue
		}
		row := models.DriverStripePayout{DeliveryID: candidate.DeliveryID, OrderID: candidate.OrderID, Amount: ToMinor(candidate.Amount, candidate.Currency), Currency: candidate.Currency, Destination: candidate.Destination, Mode: candidate.Mode, Status: "pending"}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func runDriverStripePayoutScan(ctx context.Context) {
	db := database.DB.WithContext(ctx)
	if cutover, ok := driverStripePayoutCutover(db); ok {
		if err := queueDriverStripePayouts(db, cutover); err != nil {
			log.Printf("courier-stripe: candidate queue unavailable")
		}
	}
	var pending []models.DriverStripePayout
	if err := db.Where("status='pending'").Order("created_at").Limit(100).Find(&pending).Error; err != nil {
		return
	}
	for _, row := range pending {
		if ctx.Err() != nil {
			return
		}
		client := GetStripeFor(row.Mode, StripeMarketForCurrency(row.Currency))
		if client == nil || (models.IsTestMode(row.Mode) != client.IsTestMode()) {
			continue
		}
		var order models.Order
		if err := db.First(&order, "id=?", row.OrderID).Error; err != nil {
			continue
		}
		if order.PaymentStatus != models.PaymentCompleted || !strings.EqualFold(order.Currency, row.Currency) {
			continue
		}
		intent, err := client.FetchPaymentIntent(ctx, order.StripePaymentIntentID)
		if err != nil || intent.Status != "succeeded" || !strings.EqualFold(intent.Currency, row.Currency) || intent.Livemode == models.IsTestMode(row.Mode) {
			continue
		}
		if err := processDriverStripePayout(ctx, db, row.DeliveryID, client, time.Now().UTC()); err != nil {
			log.Printf("courier-stripe: delivery %s remains pending", row.DeliveryID)
		}
	}
}

// StartDriverStripePayoutCron retries persisted courier transfers across restarts.
func StartDriverStripePayoutCron(ctx context.Context) {
	go func() {
		runDriverStripePayoutScan(ctx)
		ticker := time.NewTicker(driverStripePayoutInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runDriverStripePayoutScan(ctx)
			}
		}
	}()
}
