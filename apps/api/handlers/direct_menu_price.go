package handlers

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"gorm.io/gorm"

	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

const directMenuKey = "pricing.direct_menu_adjustment_percent.au_nz"

func directMenuRate(db *gorm.DB) (float64, error) {
	var setting models.PlatformSettings
	if err := db.Select("value").Where("key = ?", directMenuKey).Take(&setting).Error; err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(setting.Value), 64)
	bps := math.Round(value * 100)
	if err != nil || !(value >= 0 && value < 100 && value == bps/100) {
		return 0, fmt.Errorf("invalid %s", directMenuKey)
	}
	return bps, nil
}

// Read once per request, including mixed-kitchen searches. A missing or
// corrupt rate must never silently change an order total.
type menuPricing struct {
	loaded bool
	bps    float64
}

func (p *menuPricing) rate(c *gin.Context, chef *models.ChefProfile) (float64, bool) {
	if !adjustedKitchen(chef) {
		return 0, true
	}
	if !p.loaded {
		rate, err := directMenuRate(database.DB.WithContext(c.Request.Context()))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Menu pricing temporarily unavailable"})
			return 0, false
		}
		p.bps, p.loaded = rate, true
	}
	return p.bps, true
}

func directMenuAmount(amount, bps float64) float64 {
	cents := math.Round(amount * 100)
	return (cents + math.Round(cents*bps/10000)) / 100
}

func adjustedKitchen(chef *models.ChefProfile) bool {
	return (chef.PayoutCountry == "AU" || chef.PayoutCountry == "NZ") && services.KitchenDirect(chef)
}

// Apply once to a copy of database prices, never to a cart subtotal, a saved
// order or the vendor editor. The vendor receives this as food revenue. Direct
// Stripe charges still carry zero application fee and zero commission.
func customerMenuItem(chef *models.ChefProfile, bps float64, item models.MenuItem) models.MenuItem {
	if bps == 0 || !adjustedKitchen(chef) {
		return item
	}
	base := item.Price
	item.Price = directMenuAmount(base, bps)
	item.ComparePrice = directMenuAmount(item.ComparePrice, bps)
	item.Description = fmt.Sprintf("Includes %.2f%% menu price adjustment. %s", bps/100, item.Description)
	item.ModifierGroups = append([]models.ModifierGroup(nil), item.ModifierGroups...)
	for i := range item.ModifierGroups {
		group := &item.ModifierGroups[i]
		group.Options = append([]models.ModifierOption(nil), group.Options...)
		for j := range group.Options {
			option := &group.Options[j]
			if group.Required && group.MaxSelect == 1 {
				// Round the complete size once, then derive its displayed delta.
				option.PriceDelta = models.RoundAmount(directMenuAmount(base+option.PriceDelta, bps) - item.Price)
			} else {
				option.PriceDelta = directMenuAmount(option.PriceDelta, bps)
			}
		}
	}
	if item.Bakery != nil {
		spec := *item.Bakery
		spec.PricePerKg = directMenuAmount(spec.PricePerKg, bps)
		spec.Options = append([]models.BakeryOption(nil), spec.Options...)
		for i := range spec.Options {
			spec.Options[i].PriceDelta = directMenuAmount(spec.Options[i].PriceDelta, bps)
		}
		item.Bakery = &spec
	}
	return item
}
