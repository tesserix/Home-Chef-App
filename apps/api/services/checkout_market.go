package services

import (
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/homechef/api/internal/markets"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

// OrderSupplyCountry keeps delivery and pickup taxation in the kitchen's market.
func OrderSupplyCountry(chefCountry, addressCountry string, fulfillment models.FulfillmentType) (string, error) {
	country, ok := NormalizeKitchenCountry(chefCountry)
	if !ok {
		return "", fmt.Errorf("unsupported kitchen market")
	}
	addressCountry = strings.ToUpper(strings.TrimSpace(addressCountry))
	if country == "IN" && addressCountry == "" {
		addressCountry = "IN"
	}
	if fulfillment != models.FulfillmentPickup && addressCountry != country {
		return "", fmt.Errorf("delivery address must be in the kitchen's country")
	}
	return country, nil
}

// OrderCheckoutProvider keeps retries on their original gateway and routes new charges by market.
func OrderCheckoutProvider(order *models.Order) (string, error) {
	if order.StripePaymentIntentID != "" {
		if order.PaymentProvider != models.PaymentProviderStripe || order.GatewayOrderID != "" {
			return "", fmt.Errorf("conflicting payment gateway references")
		}
		return models.PaymentProviderStripe, nil
	}
	if order.GatewayOrderID != "" {
		if order.PaymentProvider != models.PaymentProviderCashfree || !strings.EqualFold(order.Currency, "INR") {
			return "", fmt.Errorf("existing payment gateway cannot be changed")
		}
		return models.PaymentProviderCashfree, nil
	}
	country := strings.ToUpper(strings.TrimSpace(order.Chef.PayoutCountry))
	if country == "" {
		country = "IN"
	}
	market, ok := markets.Lookup(country)
	if !ok {
		return "", fmt.Errorf("unsupported payment market")
	}
	if !strings.EqualFold(order.Currency, market.Currency) {
		return "", fmt.Errorf("order currency does not match payment market")
	}
	return market.PaymentProvider, nil
}

// MarketLiveEnabled reads the durable launch switch; dependency failures close new checkout.
func MarketLiveEnabled(db *gorm.DB, country string) bool {
	return KitchenLiveEnabled(db, country, uuid.Nil, "")
}

// KitchenLiveEnabled permits a staged AU launch only for the server-bound
// standalone route. Discovery and other vendors retain the country policy.
// Missing or invalid settings never authorize a staged launch.
func KitchenLiveEnabled(db *gorm.DB, country string, id uuid.UUID, route string) bool {
	market, ok := markets.Lookup(country)
	if !ok {
		return false
	}
	if market.CountryCode == "IN" {
		return true
	}
	var setting models.PlatformSettings
	if db == nil || db.Where("key = ?", "markets."+market.CountryCode+".live_enabled").First(&setting).Error != nil {
		return false
	}
	if setting.Value == "true" {
		return true
	}
	if setting.Value == "false" && IsKitchenRoute(route) && OwnerStripeAvailable(id, country) {
		return OwnerRouteMatches(db, id, country, route)
	}
	return setting.Value == "false" && country == "AU" && KitchenMarket() == country &&
		route != "" && route == KitchenRoute(id) && id.String() == os.Getenv("STRIPE_AU_PILOT_KITCHEN")
}

// DriverOrderMarketAllowed prevents mixed-market assignments and earnings.
func DriverOrderMarketAllowed(driverCountry, kitchenCountry, currency string) bool {
	driver, driverOK := NormalizeKitchenCountry(driverCountry)
	kitchen, kitchenOK := NormalizeKitchenCountry(kitchenCountry)
	market, ok := markets.Lookup(driver)
	if currency == "" && kitchen == "IN" {
		currency = "INR"
	}
	return driverOK && kitchenOK && ok && driver == kitchen && strings.EqualFold(currency, market.Currency)
}
