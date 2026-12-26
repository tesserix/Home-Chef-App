package services

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

const (
	chefStripePayoutInterval = time.Hour
	// Stripe keeps idempotency keys for 24h; past that a resend could pay twice.
	stripeReplayWindow = 23 * time.Hour
)

type chefStripeGateway interface {
	FetchPaymentIntent(context.Context, string) (*StripePaymentIntent, error)
	CreateTransfer(*StripeTransferRequest) (*StripeTransfer, error)
	CreateTransferReversal(transferID string, amount int, idempotencyKey string) error
}

// DeferChefTransfer marks an order, before it is charged, as paid to the chef on the weekly run.
func DeferChefTransfer(db *gorm.DB, order *models.Order, destination, currency string) error {
	if order.StripeDirectAccount != "" {
		return fmt.Errorf("cannot defer a direct Stripe payment")
	}
	row := models.ChefStripePayout{
		OrderID: order.ID, ChefID: order.ChefID, Destination: destination,
		Currency: strings.ToLower(currency), Mode: order.Mode, Status: "held",
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

// IsChefTransferDeferred reports whether the charge for this order carried no transfer.
func IsChefTransferDeferred(db *gorm.DB, orderID uuid.UUID) bool {
	if db == nil || !db.Migrator().HasTable(&models.ChefStripePayout{}) {
		return false
	}
	var n int64
	db.Model(&models.ChefStripePayout{}).Where("order_id = ?", orderID).Count(&n)
	return n > 0
}

func payoutZone() *time.Location {
	if loc, err := time.LoadLocation("Australia/Sydney"); err == nil {
		return loc
	}
	return time.FixedZone("AEST", 10*60*60)
}

// PayoutWeekday parses the configured payout day, defaulting to Monday.
func PayoutWeekday(name string) time.Weekday {
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(d.String(), strings.TrimSpace(name)) {
			return d
		}
	}
	return time.Monday
}

func runChefStripePayouts(ctx context.Context, db *gorm.DB, clientFor func(mode, currency string) chefStripeGateway, payday time.Weekday, now time.Time) error {
	if now.In(payoutZone()).Weekday() == payday {
		if err := queueChefStripePayouts(db); err != nil {
			return err
		}
	}
	var rows []models.ChefStripePayout
	if err := db.Where("status IN ?", []string{"pending", "paid"}).Order("created_at").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var order models.Order
		if err := db.First(&order, "id = ?", row.OrderID).Error; err != nil {
			continue
		}
		if row.Status == "paid" && order.RefundAmount <= row.RefundedAtSend {
			continue
		}
		client := clientFor(row.Mode, row.Currency)
		if client == nil {
			continue
		}
		var err error
		if row.Status == "pending" {
			err = sendChefTransfer(ctx, db, client, row, &order, now)
		} else {
			err = reverseChefTransfer(db, client, row, &order, now)
		}
		if err != nil {
			log.Printf("chef-stripe-payout: order %s: %v", row.OrderID, err)
		}
	}
	return nil
}

// queueChefStripePayouts freezes the amount of every delivered order whose hold is clear.
func queueChefStripePayouts(db *gorm.DB) error {
	var rows []models.ChefStripePayout
	if err := db.Where("status = 'held'").Order("created_at").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		var order models.Order
		if err := db.First(&order, "id = ?", row.OrderID).Error; err != nil {
			continue
		}
		if order.Status != models.OrderStatusDelivered || order.PaymentStatus != models.PaymentCompleted {
			continue
		}
		switch order.PayoutHoldStatus {
		case models.PayoutHoldReleaseEligible:
			if err := ReleaseHold(db, aggTypeOrder, order.ID); err != nil {
				log.Printf("chef-stripe-payout: release order %s: %v", order.ID, err)
				continue
			}
		case models.PayoutHoldReleased:
			if blocked, err := orderRefundBlocks(db, order.ID); err != nil || blocked {
				continue
			}
		default:
			continue
		}
		amount, status := 0, "skipped"
		if order.Total > 0 {
			kept := math.Max(order.Total-order.RefundAmount, 0) / order.Total
			amount = int(math.Round(float64(ToMinor(ChefNetPayoutFor(&order), row.Currency)) * kept))
		}
		if amount > 0 {
			status = "pending"
		}
		if err := db.Model(&models.ChefStripePayout{}).Where("order_id = ? AND status = 'held'", row.OrderID).
			Updates(map[string]any{"status": status, "amount": amount, "refunded_at_send": order.RefundAmount}).Error; err != nil {
			return err
		}
	}
	return nil
}

func sendChefTransfer(ctx context.Context, db *gorm.DB, client chefStripeGateway, row models.ChefStripePayout, order *models.Order, now time.Time) error {
	update := db.Model(&models.ChefStripePayout{}).Where("order_id = ? AND status = 'pending'", row.OrderID)
	if row.FirstAttemptAt != nil && now.Sub(*row.FirstAttemptAt) >= stripeReplayWindow {
		log.Printf("ALERT chef payout for order %s needs review", row.OrderID)
		return update.Update("status", "review_required").Error
	}
	if order.StripeDirectAccount != "" {
		return fmt.Errorf("direct Stripe orders cannot receive a platform transfer")
	}
	intent, err := client.FetchPaymentIntent(ctx, order.StripePaymentIntentID)
	if err != nil || intent.Status != "succeeded" || intent.LatestCharge == "" {
		return fmt.Errorf("payment not confirmed by stripe: %w", err)
	}
	// Recorded before the call, so a crash cannot lose the replay window.
	if row.FirstAttemptAt == nil {
		if err := db.Model(&models.ChefStripePayout{}).Where("order_id = ?", row.OrderID).Update("first_attempt_at", now).Error; err != nil {
			return err
		}
	}
	transfer, err := client.CreateTransfer(&StripeTransferRequest{
		Amount: row.Amount, Currency: row.Currency, Destination: row.Destination,
		SourceTransaction: intent.LatestCharge, TransferGroup: "order_" + row.OrderID.String(),
		IdempotencyKey: "fe3dr-chef-" + row.OrderID.String(),
		Metadata:       map[string]string{"order_id": row.OrderID.String()},
	})
	if err != nil {
		return fmt.Errorf("transfer: %w", err)
	}
	return update.Updates(map[string]any{"status": "paid", "transfer_id": transfer.ID}).Error
}

// reverseChefTransfer takes back the chef's proportion of refunds made after the transfer.
func reverseChefTransfer(db *gorm.DB, client chefStripeGateway, row models.ChefStripePayout, order *models.Order, now time.Time) error {
	remaining := order.Total - row.RefundedAtSend
	if remaining <= 0 {
		return nil
	}
	share := math.Min((order.RefundAmount-row.RefundedAtSend)/remaining, 1)
	target := int(math.Round(float64(row.Amount) * share))
	if row.ReversalTarget > row.Reversed {
		target = row.ReversalTarget // finish the unconfirmed one first, unchanged
	}
	if target <= row.Reversed {
		return nil
	}
	update := db.Model(&models.ChefStripePayout{}).Where("order_id = ? AND status = 'paid'", row.OrderID)
	if row.ReversalTarget != target {
		if err := update.Updates(map[string]any{"reversal_target": target, "reversal_at": now}).Error; err != nil {
			return err
		}
	} else if row.ReversalAt != nil && now.Sub(*row.ReversalAt) >= stripeReplayWindow {
		log.Printf("ALERT chef payout reversal for order %s needs review", row.OrderID)
		return update.Update("status", "review_required").Error
	}
	key := fmt.Sprintf("fe3dr-chef-reversal-%s-%d", row.OrderID, target)
	if err := client.CreateTransferReversal(row.TransferID, target-row.Reversed, key); err != nil {
		return fmt.Errorf("transfer reversal: %w", err)
	}
	return db.Model(&models.ChefStripePayout{}).Where("order_id = ?", row.OrderID).Update("reversed", target).Error
}

func runChefStripePayoutScan(ctx context.Context) {
	clientFor := func(mode, currency string) chefStripeGateway {
		client := GetStripeFor(mode, StripeMarketForCurrency(currency))
		if client == nil || models.IsTestMode(mode) != client.IsTestMode() {
			return nil
		}
		return client
	}
	payday := PayoutWeekday(config.AppConfig.StripePayoutWeekday)
	if err := runChefStripePayouts(ctx, database.DB.WithContext(ctx), clientFor, payday, time.Now()); err != nil {
		log.Printf("chef-stripe-payout: scan failed: %v", err)
	}
}

// StartChefStripePayoutCron runs the payout scan when no job queue is configured.
func StartChefStripePayoutCron(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(chefStripePayoutInterval)
		defer ticker.Stop()
		for {
			runChefStripePayoutScan(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
