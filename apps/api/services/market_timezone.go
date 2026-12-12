package services

import (
	"fmt"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
	"strings"
	"time"
)

// ResolveMarketTimezone resolves the registered region using persistent reference data.
func ResolveMarketTimezone(db *gorm.DB, country, region string) (string, error) {
	country, ok := NormalizeKitchenCountry(country)
	if !ok {
		return "", fmt.Errorf("unsupported country")
	}
	if country == "IN" {
		return "Asia/Kolkata", nil
	}
	region = strings.TrimSpace(region)
	region = strings.TrimSuffix(region, " Region")
	var row models.MarketTimezone
	if err := db.Where("country_code = ? AND region_code <> '' AND (lower(region_code) = lower(?) OR lower(region_name) = lower(?))", country, region, region).First(&row).Error; err != nil {
		return "", fmt.Errorf("select a supported state or region")
	}
	if _, err := time.LoadLocation(row.Timezone); err != nil {
		return "", fmt.Errorf("region timezone is unavailable")
	}
	return row.Timezone, nil
}

// KitchenLocation returns the kitchen's persisted IANA zone, with legacy country defaults.
func KitchenLocation(chef *models.ChefProfile) *time.Location {
	if chef.Timezone != "" {
		if loc, err := time.LoadLocation(chef.Timezone); err == nil {
			return loc
		}
	}
	return FiscalCalendarFor(chef.PayoutCountry).Loc
}

// OrderLocation preserves the calendar used when capacity was reserved.
func OrderLocation(order *models.Order) *time.Location {
	return optionalLocation(order.Timezone)
}

func optionalLocation(names ...string) *time.Location {
	if len(names) > 0 && names[0] != "" {
		if loc, err := time.LoadLocation(names[0]); err == nil {
			return loc
		}
	}
	return istLoc
}

func schedulingLocation(locations []*time.Location) *time.Location {
	if len(locations) > 0 && locations[0] != nil {
		return locations[0]
	}
	return istLoc
}

// DriverLocation returns the registered courier's regional calendar.
func DriverLocation(partner *models.DeliveryPartner) *time.Location {
	if partner.Timezone != "" {
		if loc, err := time.LoadLocation(partner.Timezone); err == nil {
			return loc
		}
	}
	return FiscalCalendarFor(partner.PayoutCountry).Loc
}
