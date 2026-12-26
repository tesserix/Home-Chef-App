package handlers

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"

	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

func TestSandboxReceipt(t *testing.T) {
	ok := services.StripePaymentIntent{ID: "pi_test", Amount: 1250, AmountReceived: 1250, Currency: "aud", OnBehalfOf: "acct_test", Status: "succeeded"}
	require.True(t, sandboxPaid(&ok, "acct_test", "AUD", 1250))
	require.False(t, sandboxPaid(&ok, "acct_other", "AUD", 1250))
	require.False(t, sandboxPaid(&ok, "acct_test", "NZD", 1250))
	require.False(t, sandboxPaid(&ok, "acct_test", "AUD", 100))
	ok.Livemode = true
	require.False(t, sandboxPaid(&ok, "acct_test", "AUD", 1250))
	ok.Livemode = false
	ok.Status = "processing"
	require.False(t, sandboxPaid(&ok, "acct_test", "AUD", 1250))
}

func TestPracticeDestinationOnlyForSameKitchenTestOrders(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.StripeSandbox{}))
	chef := uuid.New()
	now := time.Now()
	row := models.StripeSandbox{ChefID: chef, Country: "AU", AccountID: "acct_private", IntentID: "pi_practice", PaidAt: &now}
	require.NoError(t, db.Create(&row).Error)
	for _, tc := range []struct {
		mode, kitchenMode, currency string
		id uuid.UUID
		want string
	}{
		{"test", "test", "AUD", chef, "acct_private"},
		{"test", "live", "AUD", chef, ""},
		{"live", "test", "AUD", chef, ""},
		{"test", "test", "NZD", chef, ""},
		{"test", "test", "AUD", uuid.New(), ""},
	} {
		var order models.Order
		order.Mode, order.Chef.Mode, order.Currency = tc.mode, tc.kitchenMode, tc.currency
		order.ChefID, order.Chef.ID, order.Chef.PayoutCountry = tc.id, tc.id, "AU"
		useVerifiedTestDestination(db, &order)
		require.Equal(t, tc.want, order.Chef.StripeAccountID)
		require.Equal(t, tc.want != "", order.Chef.StripeChargesEnabled)
		require.Empty(t, order.StripePaymentIntentID)
	}
}
