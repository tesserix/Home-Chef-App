package database

import (
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestInitialSchemaSupportsLoyaltyExpiryPostgres(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("owned disposable PostgreSQL fixture required")
	}
	require.Contains(t, dsn, "127.0.0.1:5432/homechef_regional_test")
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
	var cutover models.PlatformSettings
	require.NoError(t, db.Where("key='payouts.driver_stripe_cutover_utc'").First(&cutover).Error)
	_, err = time.Parse(time.RFC3339Nano, cutover.Value)
	require.NoError(t, err)
	originalCutover := cutover.Value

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
	// Simulate populated upgrades and operator overrides before the next deployment.
	userID, chefID, driverID, orderID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO users (id,email,first_name,last_name,role,auth_pool) VALUES (?,?,'Upgrade','Fixture','chef','business')", userID, userID.String()+"@example.test").Error)
	require.NoError(t, db.Exec("INSERT INTO chef_profiles (id,user_id,business_name,payout_country,state,timezone) VALUES (?,?,?,'AU','WA','')", chefID, userID, chefID.String()).Error)
	require.NoError(t, db.Exec("INSERT INTO delivery_partners (id,user_id,payout_country,state,timezone) VALUES (?,?,'NZ','CIT','')", driverID, userID).Error)
	require.NoError(t, db.Exec("INSERT INTO orders (id,order_number,customer_id,chef_id,timezone,subtotal,total) VALUES (?,?,?,?,'',0,0)", orderID, orderID.String(), userID, chefID).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Exec("DELETE FROM orders WHERE id=?", orderID).Error)
		require.NoError(t, db.Exec("DELETE FROM delivery_partners WHERE id=?", driverID).Error)
		require.NoError(t, db.Exec("DELETE FROM chef_profiles WHERE id=?", chefID).Error)
		require.NoError(t, db.Exec("DELETE FROM users WHERE id=?", userID).Error)
	})
	require.NoError(t, Migrate())
	require.NoError(t, db.Raw("SELECT timezone FROM chef_profiles WHERE id=?", chefID).Scan(&zone).Error)
	require.Equal(t, "Australia/Perth", zone)
	require.NoError(t, db.Raw("SELECT timezone FROM delivery_partners WHERE id=?", driverID).Scan(&zone).Error)
	require.Equal(t, "Pacific/Chatham", zone)
	zone = ""
	require.NoError(t, db.Raw("SELECT timezone FROM orders WHERE id=?", orderID).Scan(&zone).Error)
	require.Empty(t, zone, "legacy orders keep their original capacity calendar")
	require.NoError(t, db.Exec("UPDATE platform_settings SET value='true' WHERE key='markets.AU.live_enabled'").Error)
	payout := models.DriverStripePayout{DeliveryID: uuid.New(), OrderID: orderID, Amount: 1234, Currency: "aud", Destination: "acct_saved", Mode: "live", Status: "paid", TransferID: "tr_saved"}
	require.NoError(t, db.Create(&payout).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Delete(&models.DriverStripePayout{}, "delivery_id=?", payout.DeliveryID).Error)
	})
	require.NoError(t, db.Exec("UPDATE chef_profiles SET timezone='Australia/Adelaide' WHERE id=?", chefID).Error)
	require.NoError(t, Migrate())
	require.NoError(t, db.Raw("SELECT timezone FROM chef_profiles WHERE id=?", chefID).Scan(&zone).Error)
	require.Equal(t, "Australia/Adelaide", zone, "preserve operator settings on redeployment")
	var setting models.PlatformSettings
	require.NoError(t, db.Where("key='markets.AU.live_enabled'").First(&setting).Error)
	require.Equal(t, "true", setting.Value)
	var saved models.DriverStripePayout
	require.NoError(t, db.First(&saved, "delivery_id=?", payout.DeliveryID).Error)
	require.Equal(t, "acct_saved", saved.Destination)
	require.Equal(t, "tr_saved", saved.TransferID)
	require.NoError(t, db.Where("key='payouts.driver_stripe_cutover_utc'").First(&cutover).Error)
	require.Equal(t, originalCutover, cutover.Value, "payout cutover must persist across deployment migrations")
	require.NoError(t, db.First(&australia, "code = 'AU'").Error)
	require.Equal(t, "Operator label", australia.Name)
}
