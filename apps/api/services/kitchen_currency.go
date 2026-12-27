package services

import (
	"strings"

	"gorm.io/gorm"

	"github.com/homechef/api/models"
)

// KitchenCurrency resolves the registered market. An unknown market must never
// turn a local price into a rupee amount.
func KitchenCurrency(db *gorm.DB, country string) string {
	var row models.Country
	code := strings.ToUpper(strings.TrimSpace(country))
	if len(code) != 2 || db.Select("currency_code").Take(&row, "code = ?", code).Error != nil {
		return ""
	}
	currency := strings.ToUpper(strings.TrimSpace(row.CurrencyCode))
	if len(currency) != 3 {
		return ""
	}
	for _, r := range currency {
		if r < 'A' || r > 'Z' {
			return ""
		}
	}
	return currency
}
