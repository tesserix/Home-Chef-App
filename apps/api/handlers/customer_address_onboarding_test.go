package handlers

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCustomerOnboardingAddress(t *testing.T) {
	old := config.AppConfig
	config.AppConfig = nil
	t.Cleanup(func() { config.AppConfig = old })
	for _, country := range []string{"AU", "IN", "NZ", "failure"} {
		t.Run(country, func(t *testing.T) {
			db := setupCustomerDPDPDB(t)
			uid := seedUser(t, db, "customer@example.com", "customer")
			for _, sql := range []string{
				"ALTER TABLE addresses ADD COLUMN line2 text", "ALTER TABLE addresses ADD COLUMN latitude real", "ALTER TABLE addresses ADD COLUMN longitude real", "ALTER TABLE addresses ADD COLUMN is_default boolean DEFAULT false",
				"CREATE UNIQUE INDEX single_default ON addresses(user_id) WHERE is_default=1",
				"CREATE TABLE customer_profiles(id text PRIMARY KEY, user_id text UNIQUE, onboarding_completed boolean DEFAULT false,onboarding_step integer,preferred_currency text,updated_at datetime)",
			} {
				require.NoError(t, db.Exec(sql).Error)
			}
			require.NoError(t, db.Exec("INSERT INTO customer_profiles(id,user_id) VALUES (?,?)", uuid.New(), uid).Error)
			seedAddress(t, db, uid, "Old street")
			require.NoError(t, db.Exec("UPDATE addresses SET is_default=true").Error)
			code := country
			if country == "failure" {
				code = "AU"
				require.NoError(t, db.Exec("CREATE TRIGGER reject_address BEFORE INSERT ON addresses BEGIN SELECT RAISE(ABORT,'storage failure'); END").Error)
			}
			payload := gin.H{"addressLabel": "Office", "addressLine1": "12 New Road", "addressCity": "Town", "addressState": "Region", "addressPostalCode": map[string]string{"IN": "560001", "AU": "3000", "NZ": "1010"}[code], "addressCountry": code}
			finish := func() int {
				return callSelf(t, uid, "POST", "/complete", func(r *gin.Engine) { r.POST("/complete", NewCustomerHandler().CompleteOnboarding) }, payload).Code
			}
			status := finish()
			var profile models.CustomerProfile
			require.NoError(t, db.First(&profile).Error)
			var active models.Address
			require.NoError(t, db.Where("is_default = ?", true).First(&active).Error)
			if country == "failure" {
				require.Equal(t, 500, status)
				require.False(t, profile.OnboardingCompleted)
				require.Equal(t, "Old street", active.Line1)
				return
			}
			require.Equal(t, 200, status)
			require.True(t, profile.OnboardingCompleted)
			require.Equal(t, "12 New Road", active.Line1)
			require.Equal(t, "Office", active.Label)
			require.Equal(t, code, active.Country)
			require.Equal(t, 200, finish())
			var total int64
			require.NoError(t, db.Model(&models.Address{}).Count(&total).Error)
			require.Equal(t, int64(2), total)
		})
	}
}

func TestOnboardingStatusSeparatesMissingProfileFromOutage(t *testing.T) {
	db := setupCustomerDPDPDB(t)
	uid := seedUser(t, db, "profile@example.com", "customer")
	status := func() int {
		return callSelf(t, uid, "GET", "/status", func(r *gin.Engine) { r.GET("/status", NewCustomerHandler().GetOnboardingStatus) }, nil).Code
	}
	require.Equal(t, 503, status())
	require.NoError(t, db.Exec("CREATE TABLE customer_profiles(id text PRIMARY KEY, user_id text UNIQUE, onboarding_completed boolean DEFAULT false,onboarding_step integer)").Error)
	require.Equal(t, 200, status())
}
