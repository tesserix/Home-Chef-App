package handlers

import (
	"fmt"
	"math"

	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

const menuAdjustmentBPS = 399

func directMenuAmount(amount float64) float64 {
	cents := math.Round(amount * 100)
	return (cents + math.Round(cents*menuAdjustmentBPS/10000)) / 100
}

func adjustedKitchen(chef *models.ChefProfile) bool {
	return (chef.PayoutCountry == "AU" || chef.PayoutCountry == "NZ") && services.KitchenDirect(chef)
}

// Apply once to a copy of database prices, never to a cart subtotal, a saved
// order or the vendor editor. The vendor receives this as food revenue. Direct
// Stripe charges still carry zero application fee and zero commission.
func customerMenuItem(chef *models.ChefProfile, item models.MenuItem) models.MenuItem {
	if !adjustedKitchen(chef) {
		return item
	}
	base := item.Price
	item.Price = directMenuAmount(base)
	item.ComparePrice = directMenuAmount(item.ComparePrice)
	item.Description = fmt.Sprintf("Includes %.2f%% menu price adjustment. %s", float64(menuAdjustmentBPS)/100, item.Description)
	item.ModifierGroups = append([]models.ModifierGroup(nil), item.ModifierGroups...)
	for i := range item.ModifierGroups {
		group := &item.ModifierGroups[i]
		group.Options = append([]models.ModifierOption(nil), group.Options...)
		for j := range group.Options {
			option := &group.Options[j]
			if group.Required && group.MaxSelect == 1 {
				// Round the complete size once, then derive its displayed delta.
				option.PriceDelta = models.RoundAmount(directMenuAmount(base+option.PriceDelta) - item.Price)
			} else {
				option.PriceDelta = directMenuAmount(option.PriceDelta)
			}
		}
	}
	if item.Bakery != nil {
		spec := *item.Bakery
		spec.PricePerKg = directMenuAmount(spec.PricePerKg)
		spec.Options = append([]models.BakeryOption(nil), spec.Options...)
		for i := range spec.Options {
			spec.Options[i].PriceDelta = directMenuAmount(spec.Options[i].PriceDelta)
		}
		item.Bakery = &spec
	}
	return item
}
