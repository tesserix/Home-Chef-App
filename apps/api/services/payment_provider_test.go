package services

import (
	"context"
	"testing"
	"time"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupProviderDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupReconcileDB(t)
	require.NoError(t, db.AutoMigrate(&models.PaymentProviderState{}, &models.ChefStripePayout{}))
	require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS refund_transactions (id TEXT, order_id TEXT, status TEXT, currency_code TEXT)`).Error)
	return db
}

func TestPaymentProvider_DisableThenRestoreWithinWindow(t *testing.T) {
	db := setupProviderDB(t)
	now := time.Now()
	require.True(t, PaymentProviderActive(db, "AU", "stripe"), "no row means stripe stays on")
	require.False(t, PaymentProviderActive(db, "AU", "square"))

	require.NoError(t, DisablePaymentProvider(db, "AU", "stripe", now))
	require.False(t, PaymentProviderActive(db, "AU", "stripe"))
	require.True(t, PaymentProviderActive(db, "NZ", "stripe"))

	require.NoError(t, ActivatePaymentProvider(db, "AU", "stripe", now.Add(29*24*time.Hour)))
	require.True(t, PaymentProviderActive(db, "AU", "stripe"))
	require.Error(t, ActivatePaymentProvider(db, "AU", "square", now), "no square adapter yet")
}

func TestPaymentProvider_PurgesKeysAfterThirtyDays(t *testing.T) {
	db := setupProviderDB(t)
	start := time.Now()
	require.NoError(t, DisablePaymentProvider(db, "AU", "stripe", start))
	var deleted []string
	remove := func(_ context.Context, name string) error { deleted = append(deleted, name); return nil }

	require.NoError(t, purgeDisabledProviders(context.Background(), db, remove, start.Add(29*24*time.Hour)))
	require.Empty(t, deleted)

	require.NoError(t, purgeDisabledProviders(context.Background(), db, remove, start.Add(31*24*time.Hour)))
	require.Len(t, deleted, 8)
	require.Contains(t, deleted, "prod-homechef-stripe-au-secret-key")
	require.Contains(t, deleted, "prod-homechef-stripe-au-test-webhook-secret")

	var row models.PaymentProviderState
	require.NoError(t, db.First(&row).Error)
	require.Equal(t, models.PaymentProviderPurged, row.State)
}

func TestPaymentProvider_PurgeWaitsForOpenMoney(t *testing.T) {
	db := setupProviderDB(t)
	start := time.Now()
	require.NoError(t, DisablePaymentProvider(db, "AU", "stripe", start))
	require.NoError(t, db.Create(&models.ChefStripePayout{Currency: "aud", Status: "held", Destination: "acct_1"}).Error)
	remove := func(context.Context, string) error { t.Fatal("must not delete keys while money is owed"); return nil }

	require.NoError(t, purgeDisabledProviders(context.Background(), db, remove, start.Add(31*24*time.Hour)))
}

func TestDisabledStripeRetentionIsMarketScoped(t *testing.T) {
	db := setupProviderDB(t)
	require.NoError(t, db.AutoMigrate(&models.StripeCredential{}))
	for _, scope := range []string{"stripe/v1/platform/AU/test", "stripe/v1/vendor/kitchen/AU/live/acct_ab", "stripe/v1/platform/NZ/live", "stripe/v1/vendor/kitchen/NZ/test/acct_au"} {
		require.NoError(t, db.Create(&models.StripeCredential{Scope: scope, Ciphertext: []byte("fixture")}).Error)
	}
	start := time.Now()
	require.NoError(t, DisablePaymentProvider(db, "AU", "stripe", start))
	remove := func(context.Context, string) error { return nil }
	require.NoError(t, purgeDisabledProviders(t.Context(), db, remove, start.Add(31*24*time.Hour)))
	var remaining []string
	require.NoError(t, db.Model(&models.StripeCredential{}).Pluck("scope", &remaining).Error)
	require.ElementsMatch(t, []string{"stripe/v1/platform/NZ/live", "stripe/v1/vendor/kitchen/NZ/test/acct_au"}, remaining)
}
