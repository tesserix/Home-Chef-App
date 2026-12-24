package services

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func marketFeesDB(t *testing.T, settings map[string]string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE platform_settings (id text, key text, value text, type text, updated_by text, updated_at datetime, created_at datetime)`).Error; err != nil {
		t.Fatal(err)
	}
	for k, v := range settings {
		if err := db.Exec(`INSERT INTO platform_settings (key, value) VALUES (?, ?)`, k, v).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestMarketFees(t *testing.T) {
	tests := []struct {
		name           string
		settings       map[string]string
		currency       string
		wantCommission float64
		wantFeePct     float64
	}{
		{"australia defaults", nil, "AUD", 0.025, 2.99},
		{"lowercase currency", nil, "aud", 0.025, 2.99},
		{"india unchanged", nil, "INR", 0.06, 4.99},
		{"new zealand unchanged", nil, "NZD", 0.06, 4.99},
		{"australia override", map[string]string{"payout.commission_rate.aud": "0.05", "pricing.platform_fee_percent.aud": "3"}, "AUD", 0.05, 3},
		{"australia explicit zero fee", map[string]string{"pricing.platform_fee_percent.aud": "0"}, "AUD", 0.025, 0},
		{"invalid override ignored", map[string]string{"payout.commission_rate.aud": "2", "pricing.platform_fee_percent.aud": "-1"}, "AUD", 0.025, 2.99},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := marketFeesDB(t, tc.settings)
			if got := CommissionRateForCurrency(db, tc.currency); got != tc.wantCommission {
				t.Errorf("commission = %v, want %v", got, tc.wantCommission)
			}
			if got := PlatformFeePercentFor(db, tc.currency, 4.99); got != tc.wantFeePct {
				t.Errorf("platform fee = %v, want %v", got, tc.wantFeePct)
			}
		})
	}
}

func TestAustralianZeroCommissionIsNotReplacedByDefault(t *testing.T) {
	aud := ComputeOrderEarnings(EarningsInput{Currency: "AUD", ItemRevenue: 100}, "")
	if aud.PlatformCommission != 0 || aud.NetPayout != 100 {
		t.Errorf("AUD commission = %v net = %v, want 0 and 100", aud.PlatformCommission, aud.NetPayout)
	}
	inr := ComputeOrderEarnings(EarningsInput{Currency: "INR", ItemRevenue: 100}, "")
	if inr.PlatformCommission != 6 {
		t.Errorf("INR unset commission = %v, want 6", inr.PlatformCommission)
	}
	if got := ResolveCommissionRate(0, 0.06, "AUD"); got != 0 {
		t.Errorf("AUD frozen zero = %v, want 0", got)
	}
	if got := ResolveCommissionRate(0, 0.08, "INR"); got != 0.08 {
		t.Errorf("INR unset = %v, want fallback", got)
	}
}
