package services

import (
	"context"
	"testing"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSeedLocationsIncludesAllServedMarkets(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	for _, ddl := range []string{
		`CREATE TABLE currencies (id text PRIMARY KEY, code text UNIQUE, name text, symbol text, decimal_places integer, is_active boolean, created_at datetime)`,
		`CREATE TABLE countries (code text PRIMARY KEY, name text, native_name text, calling_code text, currency_code text, flag_emoji text, region text, created_at datetime, updated_at datetime)`,
		`CREATE TABLE states (id text PRIMARY KEY, country_code text, code text, name text, type text, created_at datetime, updated_at datetime)`,
		`CREATE TABLE cities (id text PRIMARY KEY, state_id text REFERENCES states(id), name text, is_major boolean, latitude real, longitude real, created_at datetime, updated_at datetime)`,
		`CREATE TABLE postcodes (code text PRIMARY KEY, city_id text, area_name text, created_at datetime, updated_at datetime)`,
	} {
		require.NoError(t, db.Exec(ddl).Error)
	}
	require.NoError(t, SeedLocations(context.Background(), db))
	for _, tc := range []struct {
		country, currency, phone string
		regions                  int
	}{
		{"IN", "INR", "+91", 36}, {"AU", "AUD", "+61", 8}, {"NZ", "NZD", "+64", 17},
	} {
		var country models.Country
		require.NoError(t, db.First(&country, "code = ?", tc.country).Error)
		require.Equal(t, tc.currency, country.CurrencyCode)
		require.Equal(t, tc.phone, country.CallingCode)
		var currency models.Currency
		require.NoError(t, db.First(&currency, "code = ?", tc.currency).Error)
		require.True(t, currency.IsActive)
		require.Equal(t, 2, currency.DecimalPlaces)
		var states []models.State
		require.NoError(t, db.Where("country_code = ?", tc.country).Find(&states).Error)
		require.Len(t, states, tc.regions, tc.country)
		if tc.country == "IN" {
			continue // India's existing city catalogue is intentionally representative.
		}
		for _, state := range states {
			var count int64
			require.NoError(t, db.Model(&models.City{}).Where("state_id = ?", state.ID).Count(&count).Error)
			require.Positive(t, count, state.ID)
		}
	}
	var before int64
	require.NoError(t, db.Model(&models.City{}).Count(&before).Error)
	require.NoError(t, db.Model(&models.Country{}).Where("code = 'AU'").Update("name", "Custom name").Error)
	require.NoError(t, SeedLocations(context.Background(), db))
	var after int64
	require.NoError(t, db.Model(&models.City{}).Count(&after).Error)
	require.Equal(t, before, after, "seeding must not duplicate cities")
	var country models.Country
	require.NoError(t, db.First(&country, "code = 'AU'").Error)
	require.Equal(t, "Custom name", country.Name, "seeding preserves operator updates")
}
