package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func sandboxPaid(pi *services.StripePaymentIntent, account, currency string, amount int) bool {
	return pi != nil && !pi.Livemode && pi.ID != "" && account != "" &&
		((pi.AccountContext == "" && pi.OnBehalfOf == account) || (pi.AccountContext == account && pi.OnBehalfOf == "")) && strings.EqualFold(pi.Currency, currency) &&
		pi.Amount == amount && pi.AmountReceived == amount && pi.Status == "succeeded"
}

// Sandbox is owner-scoped by KitchenScope. Neither the merchant nor the
// credential environment is ever taken from a device.
func (h *StripeConnectHandler) Sandbox(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := middleware.KitchenUserID(c)
	var chef models.ChefProfile
	db := database.DB.WithContext(c.Request.Context())
	if !ok || db.Where("user_id = ?", user).First(&chef).Error != nil {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	country := strings.ToUpper(chef.PayoutCountry)
	if country != "AU" && country != "NZ" {
		c.JSON(422, gin.H{"error": "Stripe practice is unavailable for this market."})
		return
	}
	live := services.GetStripeFor(models.ChefModeLive, country)
	st := services.GetStripeFor(models.ChefModeTest, country)
	configured := st != nil && st.IsTestMode()
	direct := services.DirectStripeEnabled(country, models.ChefModeTest)
	status := gin.H{"directCharges": direct, "configured": configured, "country": country, "liveConfigured": live != nil && !live.IsTestMode() && !chef.IsTestMode()}
	if !configured {
		if c.Request.Method == http.MethodGet {
			c.JSON(200, status)
		} else {
			c.JSON(503, gin.H{"error": "Stripe sandbox is not configured for this market yet."})
		}
		return
	}
	action := c.Param("action")
	if direct {
		db = db.Table("stripe_direct_sandboxes").Session(&gorm.Session{})
	}
	var row models.StripeSandbox
	scope := db.Where("chef_id = ? AND country = ?", chef.ID, country)
	err := scope.Session(&gorm.Session{}).First(&row).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(503, gin.H{"error": "Cannot load practice account."})
		return
	}
	if row.AccountID == "" && action == "connect" {
		var acct *services.StripeConnectAccountResponse
		if direct {
			acct, err = st.CreateDirectMerchant(c.Request.Context(), chef.ID.String(), country, chef.ID.String()+"@example.com")
		} else {
			acct, err = st.CreatePracticeAccount(c.Request.Context(), chef.ID.String(), country)
		}
		if err != nil || acct == nil || acct.ID == "" || acct.Country != country {
			c.JSON(502, gin.H{"error": "Stripe could not create a test account. Check sandbox Connect setup."})
			return
		}
		row = models.StripeSandbox{ChefID: chef.ID, Country: country, AccountID: acct.ID}
		if db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error != nil ||
			scope.Session(&gorm.Session{}).Where("account_id = ?", acct.ID).First(&row).Error != nil {
			c.JSON(409, gin.H{"error": "Refresh your practice account and try again."})
			return
		}
	}
	if row.AccountID == "" {
		if action == "" {
			c.JSON(200, status)
		} else {
			c.JSON(409, gin.H{"error": "Connect a test account first."})
		}
		return
	}
	status["connected"] = true
	status["paid"] = row.PaidAt != nil
	switch action {
	case "connect":
		base := vendorPortalBaseURL() + "/settings?sandbox="
		link, err := st.CreateAccountLink(row.AccountID, base+"refresh", base+"done")
		if err != nil || link == nil || !strings.HasPrefix(link.URL, "https://connect.stripe.com/") {
			c.JSON(502, gin.H{"error": "Unable to open Stripe test onboarding."})
			return
		}
		status["onboardingUrl"] = link.URL
	case "", "checkout":
		acct, err := st.FetchConnectAccount(row.AccountID)
		if err != nil || acct == nil || acct.ID != row.AccountID || acct.Country != country {
			c.JSON(502, gin.H{"error": "Could not verify the test account with Stripe."})
			return
		}
		ready := acct.Charges
		if direct {
			ready = services.ValidStripeAccount(row.AccountID) && acct.DirectReady(row.AccountID, country)
		}
		status["ready"] = ready
		if action == "checkout" && row.PaidAt == nil {
			if !ready {
				c.JSON(409, gin.H{"error": "Stripe has not enabled test payments. Complete test onboarding first."})
				return
			}
			currency := strings.ToUpper(services.CurrencyForCountry(country))
			if direct {
				st = st.ForOrder(&models.Order{StripeDirectAccount: row.AccountID, Currency: currency})
			}
			pi, err := st.PracticePayment(c.Request.Context(), row.AccountID, currency, 1250)
			if err != nil || !sandboxPaid(pi, row.AccountID, currency, 1250) {
				c.JSON(502, gin.H{"error": "Stripe did not confirm the practice payment."})
				return
			}
			if err := scope.Where("paid_at IS NULL AND account_id = ?", row.AccountID).
				Model(&models.StripeSandbox{}).Updates(map[string]any{"intent_id": pi.ID, "paid_at": time.Now().UTC()}).Error; err != nil {
				c.JSON(503, gin.H{"error": "Refresh to retry saving your test result."})
				return
			}
			status["paid"] = true
		}
	default:
		c.AbortWithStatus(404)
		return
	}
	c.JSON(200, status)
}

// useVerifiedTestDestination binds only this in-memory test order. The practice
// payment itself must never be copied to an order or used as proof of payment.
func useVerifiedTestDestination(db *gorm.DB, order *models.Order) {
	if order.StripeDirectAccount != "" {
		if order.Mode == models.ChefModeTest && order.ChefID == order.Chef.ID &&
			strings.EqualFold(order.Currency, services.CurrencyForCountry(order.Chef.PayoutCountry)) {
			useDirectPractice(db, &order.Chef)
		}
		return
	}
	if order.Mode != models.ChefModeTest || !order.Chef.IsTestMode() ||
		order.ChefID != order.Chef.ID || order.Chef.StripeAccountID != "" ||
		order.Currency != "AUD" || order.Chef.PayoutCountry != "AU" ||
		order.PaymentMethod == services.StripeReaderMethod {
		return
	}
	var row models.StripeSandbox
	if err := db.Where("chef_id = ? AND country = ? AND paid_at IS NOT NULL AND intent_id <> ''", order.ChefID, "AU").
		Take(&row).Error; err != nil || !strings.HasPrefix(row.AccountID, "acct_") {
		return
	}
	order.Chef.StripeAccountID = row.AccountID
	order.Chef.StripeChargesEnabled = true
}

// A verified practice receipt can supply an account, never payment for a meal.
func useDirectPractice(db *gorm.DB, chef *models.ChefProfile) {
	if chef.Mode != models.ChefModeTest || chef.StripeAccountID != "" ||
		(chef.PayoutCountry != "AU" && chef.PayoutCountry != "NZ") {
		return
	}
	var receipt models.StripeDirectSandbox
	if err := db.Where("chef_id = ? AND country = ? AND paid_at IS NOT NULL AND intent_id <> ''",
		chef.ID, chef.PayoutCountry).Take(&receipt).Error; err != nil || !services.ValidStripeAccount(receipt.AccountID) {
		return
	}
	chef.StripeAccountID = receipt.AccountID
	chef.StripeChargesEnabled = true
	chef.StripePayoutsEnabled = true
}
