package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

// ProviderKeyRetention is how long a disabled provider keeps its stored keys.
const ProviderKeyRetention = 30 * 24 * time.Hour

var ErrProviderUnavailable = errors.New("payment provider is not available yet")

// SelectablePaymentProviders maps each provider to whether it has a working adapter.
var SelectablePaymentProviders = map[string]bool{"stripe": true, "square": false}

// PaymentProviderState returns the stored row, or the default when none was saved.
func PaymentProviderState(db *gorm.DB, country, provider string) (models.PaymentProviderState, error) {
	row := models.PaymentProviderState{Country: country, Provider: provider, State: models.PaymentProviderDisabled}
	if provider == "stripe" {
		row.State = models.PaymentProviderActiveState
	}
	if db == nil || !db.Migrator().HasTable(&models.PaymentProviderState{}) {
		return row, nil
	}
	var stored []models.PaymentProviderState
	if err := db.Where("country = ? AND provider = ?", country, provider).Limit(1).Find(&stored).Error; err != nil {
		return row, err
	}
	if len(stored) == 1 {
		return stored[0], nil
	}
	return row, nil
}

// PaymentProviderActive reports whether the provider may take new payments.
func PaymentProviderActive(db *gorm.DB, country, provider string) bool {
	row, err := PaymentProviderState(db, country, provider)
	return err == nil && row.State == models.PaymentProviderActiveState
}

func saveProviderState(db *gorm.DB, row models.PaymentProviderState) error {
	return db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
}

// ActivatePaymentProvider turns one provider on and every other off for the country.
func ActivatePaymentProvider(db *gorm.DB, country, provider string, now time.Time) error {
	if !SelectablePaymentProviders[provider] {
		return ErrProviderUnavailable
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for other := range SelectablePaymentProviders {
			if other != provider && PaymentProviderActive(tx, country, other) {
				if err := DisablePaymentProvider(tx, country, other, now); err != nil {
					return err
				}
			}
		}
		return saveProviderState(tx, models.PaymentProviderState{Country: country, Provider: provider, State: models.PaymentProviderActiveState})
	})
}

// DisablePaymentProvider stops new payments and starts the retention clock.
func DisablePaymentProvider(db *gorm.DB, country, provider string, now time.Time) error {
	if _, known := SelectablePaymentProviders[provider]; !known {
		return ErrProviderUnavailable
	}
	current, err := PaymentProviderState(db, country, provider)
	if err != nil || current.State != models.PaymentProviderActiveState {
		return err
	}
	return saveProviderState(db, models.PaymentProviderState{Country: country, Provider: provider, State: models.PaymentProviderDisabled, DisabledAt: &now})
}

// providerHasOpenMoney blocks a purge while keys are still needed to settle something.
func providerHasOpenMoney(db *gorm.DB, country string) (bool, error) {
	currency := map[string]string{"AU": "aud", "NZ": "nzd"}[country]
	var refunds, payouts, payments int64
	if err := db.Table("refund_transactions").Where("status = ? AND LOWER(currency_code) = ?", models.RefundTxnPending, currency).Count(&refunds).Error; err != nil {
		return false, err
	}
	if err := db.Model(&models.ChefStripePayout{}).Where("currency = ? AND status IN ?", currency, []string{"held", "pending", "review_required"}).Count(&payouts).Error; err != nil {
		return false, err
	}
	err := db.Model(&models.Order{}).
		Where("LOWER(currency) = ? AND stripe_payment_intent_id <> '' AND payment_status = ? AND status <> ?", currency, models.PaymentPending, models.OrderStatusCancelled).
		Count(&payments).Error
	return refunds+payouts+payments > 0, err
}

func purgeDisabledProviders(ctx context.Context, db *gorm.DB, remove func(context.Context, string) error, now time.Time) error {
	var rows []models.PaymentProviderState
	if err := db.Where("state = ? AND disabled_at <= ?", models.PaymentProviderDisabled, now.Add(-ProviderKeyRetention)).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if row.Provider != "stripe" {
			continue
		}
		open, err := providerHasOpenMoney(db, row.Country)
		if err != nil {
			return err
		}
		if open {
			log.Printf("ALERT payment keys for %s %s are past retention but money is still open", row.Country, row.Provider)
			continue
		}
		if err := purgeStripeVault(db, row.Country, now.Add(-ProviderKeyRetention)); err != nil {
			return err
		}
		for _, mode := range []string{models.ChefModeLive, models.ChefModeTest} {
			secret, publishable, webhook, keyID := StripeSecretNames(mode, row.Country)
			for _, name := range []string{secret, publishable, webhook, keyID} {
				if err := remove(ctx, name); err != nil {
					return fmt.Errorf("purge %s: %w", strings.ToLower(row.Country), err)
				}
			}
			InvalidateStripeFor(mode, row.Country)
		}
		if err := db.Model(&models.PaymentProviderState{}).
			Where("country = ? AND provider = ? AND state = ?", row.Country, row.Provider, models.PaymentProviderDisabled).
			Update("state", models.PaymentProviderPurged).Error; err != nil {
			return err
		}
	}
	return nil
}

func runPaymentProviderPurge(ctx context.Context) {
	if err := purgeDisabledProviders(ctx, database.DB.WithContext(ctx), DeletePlatformSecret, time.Now()); err != nil {
		log.Printf("payment-provider-purge: %v", err)
	}
}

// StartPaymentProviderPurgeCron runs the purge when no job queue is configured.
func StartPaymentProviderPurgeCron(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			runPaymentProviderPurge(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
