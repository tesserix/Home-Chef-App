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

func TestKitchenPilotIsLimitedToConfiguredAUOrder(t *testing.T) {
	db := setupPlatformSettingsDB(t)
	id := uuid.New()
	t.Setenv("STRIPE_KITCHEN_COUNTRY", "AU")
	t.Setenv("STRIPE_KITCHEN_ID", id.String())
	t.Setenv("STRIPE_KITCHEN_ACCOUNT", "acct_pilot")
	t.Setenv("STRIPE_AU_PILOT_KITCHEN", id.String())
	route := KitchenRoute(id)
	require.False(t, KitchenLiveEnabled(db, "AU", id, route))
	setSetting(t, db, "markets.AU.live_enabled", "false")
	require.True(t, KitchenLiveEnabled(db, "AU", id, route))
	require.False(t, MarketLiveEnabled(db, "AU"))
	require.False(t, KitchenLiveEnabled(db, "NZ", id, route))
	require.False(t, KitchenLiveEnabled(db, "AU", uuid.New(), route))
	require.False(t, KitchenLiveEnabled(db, "AU", id, ""))
	require.False(t, KitchenLiveEnabled(db, "AU", id, "acct_pilot"))
	require.False(t, KitchenLiveEnabled(db, "AU", id, "merchant:acct_other"))
	require.False(t, KitchenLiveEnabled(nil, "AU", id, route))
	t.Setenv("STRIPE_AU_PILOT_KITCHEN", uuid.NewString())
	require.False(t, KitchenLiveEnabled(db, "AU", id, route))
	t.Setenv("STRIPE_AU_PILOT_KITCHEN", id.String())
	require.NoError(t, db.Model(&models.PlatformSettings{}).Where("key=?", "markets.AU.live_enabled").Update("value", "invalid").Error)
	require.False(t, KitchenLiveEnabled(db, "AU", id, route))
}
