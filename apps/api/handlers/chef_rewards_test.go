package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/homechef/api/database"
)

func TestChefRewardsUsesRegisteredMarket(t *testing.T) {
	db := setupChefGuardDB(t)
	userID, chefID := seedLiveKitchen(t, db)
	for _, sql := range []string{
		"CREATE TABLE countries (code TEXT PRIMARY KEY, currency_code TEXT)",
		"INSERT INTO countries VALUES ('AU','AUD')",
		"CREATE TABLE platform_settings (key TEXT PRIMARY KEY, value TEXT, type TEXT)",
		"CREATE TABLE referral_codes (id TEXT PRIMARY KEY, user_id TEXT, code TEXT, created_at DATETIME)",
		"CREATE TABLE chef_referrals (id TEXT PRIMARY KEY, referrer_chef_id TEXT, created_at DATETIME)",
		"CREATE TABLE chef_loyalty_accounts (id TEXT PRIMARY KEY, chef_id TEXT, points REAL)",
		"CREATE TABLE chef_bonuses (referral_id TEXT, chef_id TEXT, currency TEXT, amount REAL, status TEXT, kind TEXT, created_at DATETIME)",
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	require.NoError(t, database.SeedKitchenRewards(db))
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU' WHERE id = ?", chefID).Error)
	require.NoError(t, db.Exec("INSERT INTO chef_loyalty_accounts (chef_id, points) VALUES (?, 11.36)", chefID).Error)
	require.NoError(t, db.Exec("INSERT INTO chef_bonuses (chef_id, currency, amount, status) VALUES (?, 'AUD', 5.25, 'pending'), (?, 'INR', 500, 'pending')", chefID, chefID).Error)

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", userID); c.Next() })
	r.GET("/chef/rewards", NewChefRewardsHandler().GetChefRewards)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/chef/rewards", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Referral struct {
			Currency string
			Enabled  bool
		}
		Loyalty             struct{ ConvertValue float64 }
		PendingPayoutCredit float64
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, "AUD", body.Referral.Currency)
	require.False(t, body.Referral.Enabled)
	require.Equal(t, 0.06, body.Loyalty.ConvertValue)
	require.Equal(t, 5.25, body.PendingPayoutCredit)
}
