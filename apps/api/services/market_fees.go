package services

import (
	"strconv"
	"strings"

	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

const (
	auCommissionRateKey     = "payout.commission_rate.aud"
	auPlatformFeePercentKey = "pricing.platform_fee_percent.aud"

	auDefaultCommissionRate     = 0.025
	auDefaultPlatformFeePercent = 2.99
)

func isAUD(currency string) bool {
	return strings.EqualFold(strings.TrimSpace(currency), "AUD")
}

// CommissionRateForCurrency is the rate to freeze on a new order.
func CommissionRateForCurrency(db *gorm.DB, currency string) float64 {
	if !isAUD(currency) {
		return GetCommissionRate(db)
	}
	return marketSetting(db, auCommissionRateKey, auDefaultCommissionRate, 1)
}

func CheckoutFeePercent(db *gorm.DB, chef *models.ChefProfile, fallback float64) float64 {
	if DirectStripeEnabled(chef.PayoutCountry, chef.Mode) {
		return 0
	}
	return PlatformFeePercentFor(db, CurrencyForCountry(chef.PayoutCountry), fallback)
}

// PlatformFeePercentFor keeps the policy value outside Australia.
func PlatformFeePercentFor(db *gorm.DB, currency string, policyPercent float64) float64 {
	if !isAUD(currency) {
		return policyPercent
	}
	return marketSetting(db, auPlatformFeePercentKey, auDefaultPlatformFeePercent, 100)
}

// ResolveCommissionRate reads a frozen rate; in AUD zero means zero, elsewhere unset.
func ResolveCommissionRate(frozen, fallback float64, currency string) float64 {
	if isAUD(currency) && frozen >= 0 && frozen < 1 {
		return frozen
	}
	if frozen > 0 && frozen < 1 {
		return frozen
	}
	return fallback
}

func marketSetting(db *gorm.DB, key string, fallback, below float64) float64 {
	var setting models.PlatformSettings
	if err := db.Where("key = ?", key).Limit(1).Find(&setting).Error; err != nil || setting.Value == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(setting.Value), 64)
	if err != nil || !(v >= 0 && v < below) {
		return fallback
	}
	return v
}
