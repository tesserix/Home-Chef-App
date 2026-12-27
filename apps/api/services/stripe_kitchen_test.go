package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestKitchenMerchantIsolation(t *testing.T) {
	id := uuid.New()
	t.Setenv("STRIPE_KITCHEN_COUNTRY", "AU")
	t.Setenv("STRIPE_KITCHEN_ID", id.String())
	t.Setenv("STRIPE_KITCHEN_ACCOUNT", "acct_merchant")
	t.Setenv("STRIPE_KITCHEN_SECRET", "rk_live_fixture")
	t.Setenv("STRIPE_KITCHEN_PUBLIC", "pk_live_fixture")
	t.Setenv("STRIPE_KITCHEN_WEBHOOK", "whsec_fixture")
	order := models.Order{ChefID: id, Currency: "AUD", Mode: "live", StripeDirectAccount: "merchant:acct_merchant"}
	require.NotNil(t, StripeForOrder(&order))
	require.Empty(t, StripeSDKAccount(&order))
	for _, change := range []func(*models.Order){
		func(o *models.Order) { o.ChefID = uuid.New() },
		func(o *models.Order) { o.Currency = "NZD" },
		func(o *models.Order) { o.Mode = "test" },
		func(o *models.Order) { o.StripeDirectAccount = "merchant:acct_other" },
	} {
		other := order
		change(&other)
		require.Nil(t, StripeForOrder(&other))
	}
	t.Setenv("STRIPE_KITCHEN_COUNTRY", "IN")
	require.Nil(t, StripeForOrder(&order))
	t.Setenv("STRIPE_KITCHEN_COUNTRY", "NZ")
	require.Nil(t, StripeForOrder(&order))
	order.Currency = "NZD"
	require.NotNil(t, StripeForOrder(&order))
	require.Empty(t, AuthenticateKitchenEvent("NZ", []byte("{}"), "invalid"))
	t.Setenv("STRIPE_KITCHEN_SECRET", "rk_test_invalid")
	require.Nil(t, StripeForOrder(&order))
}
