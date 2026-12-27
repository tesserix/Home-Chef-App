package handlers

import (
	"testing"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestDirectMenuPrice(t *testing.T) {
	for _, market := range []string{"AU", "NZ", "IN", "US"} {
		t.Run(market, func(t *testing.T) {
			chef := models.ChefProfile{PayoutCountry: market, StripeAccountID: "merchant:acct_fixture"}
			chef.Mode = "live"
			id := uuid.New()
			raw := models.MenuItem{Price: 12.50, Description: "Fresh dinner", ModifierGroups: []models.ModifierGroup{
				{Name: "Size", Required: true, MaxSelect: 1, Options: []models.ModifierOption{
					{ID: id, Name: "Medium", PriceDelta: 3, IsAvailable: true},
				}},
			}}
			for range 2 {
				item := customerMenuItem(&chef, raw)
				require.Equal(t, 12.5, raw.Price)
				require.Equal(t, 3.0, raw.ModifierGroups[0].Options[0].PriceDelta)
				if market != "AU" && market != "NZ" {
					require.Equal(t, raw, item)
					continue
				}
				require.Equal(t, 13.0, item.Price)
				require.Contains(t, item.Description, "3.99%")
				require.Contains(t, item.Description, "Fresh dinner")
				delta, _, err := validateAndPriceModifiers(item.ModifierGroups, []uuid.UUID{id})
				require.NoError(t, err)
				require.Equal(t, 16.12, models.RoundAmount(item.Price+delta))
				require.Equal(t, 32.24, models.RoundAmount((item.Price+delta)*2))
			}
			chef.StripeAccountID = ""
			t.Setenv("STRIPE_"+market+"_LIVE_DIRECT_CHARGES", "false")
			require.Equal(t, raw, customerMenuItem(&chef, raw))
		})
	}
}

func TestDirectMenuRounding(t *testing.T) {
	require.Equal(t, 1.30, directMenuAmount(1.25))
	require.Equal(t, 52.0, directMenuAmount(50))
	require.Equal(t, 0.0, directMenuAmount(0))
	require.Equal(t, -1.04, directMenuAmount(-1))
}

func TestAdjustedBakeryAndExtrasUseVendorSource(t *testing.T) {
	chef := models.ChefProfile{PayoutCountry: "NZ", StripeAccountID: "merchant:acct_fixture"}
	chef.Mode = "live"
	raw := models.MenuItem{Price: 10, Bakery: &models.BakerySpec{PricePerKg: 20, Options: []models.BakeryOption{{PriceDelta: 1}}},
		ModifierGroups: []models.ModifierGroup{{Options: []models.ModifierOption{{PriceDelta: 2}}}}}
	got := customerMenuItem(&chef, raw)
	require.Equal(t, 20.80, got.Bakery.PricePerKg)
	require.Equal(t, 1.04, got.Bakery.Options[0].PriceDelta)
	require.Equal(t, 2.08, got.ModifierGroups[0].Options[0].PriceDelta)
	require.Equal(t, 20.0, raw.Bakery.PricePerKg)
	require.Equal(t, 1.0, raw.Bakery.Options[0].PriceDelta)
}
