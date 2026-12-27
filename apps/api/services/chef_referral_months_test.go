package services

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

func TestReferralRequiresThreeConsecutiveLocalMonths(t *testing.T) {
	for _, market := range []struct{ country, currency, zone string }{
		{"AU", "AUD", "Australia/Melbourne"}, {"NZ", "NZD", "Pacific/Auckland"}, {"IN", "INR", "Asia/Kolkata"},
	} {
		t.Run(market.country, func(t *testing.T) {
			db := setupChefReferralDB(t)
			a, b := seedRefChef(t, db, true), seedRefChef(t, db, true)
			require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = ?, timezone = ?", market.country, market.zone).Error)
			key := "chef_monthly_referral." + market.country
			var terms string
			require.NoError(t, db.Table("platform_settings").Select("value").Where("key = ?", key).Row().Scan(&terms))
			activate := func(value string) {
				require.NoError(t, db.Exec("UPDATE platform_settings SET value = ? WHERE key = ?", value, key).Error)
			}
			terms = strings.Replace(terms, `"staged":true`, `"staged":false`, 1)
			activate(terms)
			require.False(t, KitchenRewards(db, market.country).Referral.Enabled, "no approved budget")
			activate(strings.Replace(terms, `"monthlySpendCap":0`, `"monthlySpendCap":150`, 1))
			require.NoError(t, database.SeedKitchenRewards(db))
			require.True(t, KitchenRewards(db, market.country).Loyalty.Enabled)
			ref, err := AcceptChefReferral(db, AcceptChefReferralInput{
				RefereeChefID: b.chefID, RefereeUserID: b.userID, Code: a.code,
			})
			require.NoError(t, err)
			require.Equal(t, 3, ref.QualifyingMonths)
			loc, err := time.LoadLocation(market.zone)
			require.NoError(t, err)
			start := time.Date(2025, 11, 1, 0, 0, 0, 0, loc)
			require.NoError(t, db.Exec("UPDATE chef_referrals SET created_at = ?", start.UTC()).Error)
			add := func(month, n int) {
				for i := 0; i < n; i++ {
					at := start.AddDate(0, month, 0).Add(time.Duration(i+1)*time.Minute).UTC()
					require.NoError(t, db.Exec(`INSERT INTO orders
						(id,chef_id,customer_id,created_at,delivered_at,mode,currency,status,payment_status,subtotal,total)
						VALUES (?,?,?,?,?,'live',?,'delivered','completed',15,15)`,
						uuid.New(), b.chefID, uuid.New(), at, at, market.currency).Error)
				}
			}
			add(0, 45)
			add(1, 19)
			add(2, 20)
			add(3, 20)
			end := start.AddDate(0, 5, 0)
			var count int64
			checkPending := func(now time.Time) {
				require.NoError(t, reviewMonthlyReferrals(db, now))
				require.NoError(t, db.Model(&models.ChefBonus{}).Count(&count).Error)
				require.Zero(t, count)
			}
			checkPending(end)
			add(4, 19)
			for _, invalid := range []string{
				"cloned_from_id = id", "test_session_id = id", "deleted_at = delivered_at",
				"mode = 'test'", "payment_status = 'pending'", "refund_amount = 1",
				"status = 'cancelled'", "payout_hold_status = 'disputed'", "total = 0",
				"customer_id = '" + a.userID.String() + "'", "customer_id = '" + b.userID.String() + "'",
			} {
				add(4, 1)
				require.NoError(t, db.Exec("UPDATE orders SET "+invalid+" WHERE rowid = last_insert_rowid()").Error)
			}
			add(4, 1)
			require.NoError(t, db.Exec("INSERT INTO order_issues SELECT id, 'open' FROM orders WHERE rowid = last_insert_rowid()").Error)
			checkPending(end)
			add(4, 1)
			checkPending(end.Add(-time.Second))
			require.NoError(t, reviewMonthlyReferrals(db, end))
			require.NoError(t, reviewMonthlyReferrals(db, end))
			var bonuses []models.ChefBonus
			require.NoError(t, db.Find(&bonuses).Error)
			require.Len(t, bonuses, 2)
			amounts := map[uuid.UUID]float64{}
			for _, bonus := range bonuses {
				require.Equal(t, market.currency, bonus.Currency)
				require.Equal(t, models.ChefBonusPending, bonus.Status)
				amounts[bonus.ChefID] = bonus.Amount
			}
			require.Equal(t, 100.0, amounts[a.chefID])
			require.Equal(t, 50.0, amounts[b.chefID])
		})
	}
}
