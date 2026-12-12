package database

import (
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

func TestInitialSchemaSupportsLoyaltyExpiryPostgres(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("owned disposable PostgreSQL fixture required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	previousConfig := config.AppConfig
	config.AppConfig = &config.Config{Environment: "production"}
	t.Cleanup(func() { config.AppConfig = previousConfig })
	previous := DB
	DB = db
	t.Cleanup(func() {
		DB = previous
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, Migrate())
	var zone string
	require.NoError(t, db.Raw("SELECT timezone FROM market_timezones WHERE country_code='AU' AND region_code='WA'").Scan(&zone).Error)
	require.Equal(t, "Australia/Perth", zone)
	require.NoError(t, db.Raw("SELECT timezone FROM market_timezones WHERE country_code='NZ' AND region_code='CIT'").Scan(&zone).Error)
	require.Equal(t, "Pacific/Chatham", zone)
	var australia models.Country
	require.NoError(t, db.First(&australia, "code = 'AU'").Error)
	require.Equal(t, "AUD", australia.CurrencyCode)
	for _, code := range []string{"INR", "AUD", "NZD"} {
		var currency models.Currency
		require.NoError(t, db.First(&currency, "code = ?", code).Error)
		require.True(t, currency.IsActive)
		require.Equal(t, 2, currency.DecimalPlaces)
	}
	for country, count := range map[string]int64{"AU": 8, "NZ": 17} {
		var actual int64
		require.NoError(t, db.Model(&models.State{}).Where("country_code = ?", country).Count(&actual).Error)
		require.Equal(t, count, actual)
	}
	require.NoError(t, db.Model(&models.Country{}).Where("code = 'AU'").Update("name", "Operator label").Error)
	var batches []models.LoyaltyEarnBatch
	require.NoError(t, db.Where("points_remaining > 0 AND expires_at <= now()").Find(&batches).Error)
	require.Empty(t, batches)
	require.NoError(t, Migrate())
	require.NoError(t, db.First(&australia, "code = 'AU'").Error)
	require.Equal(t, "Operator label", australia.Name)
}
