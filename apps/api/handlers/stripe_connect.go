package handlers

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/internal/markets"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

// StripeConnectHandler hosts the chef-facing endpoints for Stripe Connect
// onboarding. Kept separate from the main ChefHandler so the retired-gateway-era
// payout endpoints (GetPayoutDetails / SavePayoutDetails) don't grow a mix
// of India-specific and international-specific concerns.
type StripeConnectHandler struct{}

func NewStripeConnectHandler() *StripeConnectHandler {
	return &StripeConnectHandler{}
}

// vendorPortalBaseURL returns the URL Stripe redirects the chef back to
// after onboarding completes (or needs a fresh link). Configurable via
// VENDOR_PORTAL_BASE_URL so staging/dev work too; defaults to production.
func vendorPortalBaseURL() string {
	if v := os.Getenv("VENDOR_PORTAL_BASE_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://vendors.fe3dr.com"
}

// The workspace is an assertion, never a credential selector. Older clients
// without this parameter also get the guard for direct live writes.
func liveWorkspaceBlocked(c *gin.Context, chef *models.ChefProfile) bool {
	if kitchenStripeWorkspace(c, chef, false) {
		return true
	}
	values, requested := c.Request.URL.Query()["environment"]
	directWrite := c.Request.Method != http.MethodGet && chef.Mode == models.ChefModeLive &&
		services.DirectStripeEnabled(chef.PayoutCountry, chef.Mode)
	if !requested && !directWrite {
		return false
	}
	c.Header("Cache-Control", "no-store")
	country := chef.PayoutCountry
	var blocker string
	switch {
	case requested && (len(values) != 1 || values[0] != "live"):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Stripe environment"})
		return true
	case country != "AU" && country != "NZ":
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Unsupported Stripe market"})
		return true
	case chef.Mode != models.ChefModeLive:
		blocker = "test_kitchen"
	case !services.DirectStripeEnabled(country, models.ChefModeLive):
		blocker = "market_pending"
	case !services.PaymentProviderActive(database.DB, country, models.PaymentProviderStripe):
		blocker = "provider_disabled"
	case !services.DirectWebhookConfigured(country, models.ChefModeLive):
		blocker = "webhook_pending"
	default:
		st := services.GetStripeFor(models.ChefModeLive, country)
		if st == nil || st.IsTestMode() || !strings.HasPrefix(st.GetPublishableKey(), "pk_live_") {
			blocker = "credentials_pending"
		}
	}
	if blocker == "" {
		return false
	}
	if c.Request.Method == http.MethodGet {
		status := gin.H{"country": country, "liveBlocker": blocker, "liveAvailable": false}
		if blocker == "market_pending" && chef.StripeAccountID != "" {
			status["legacyAccountId"] = chef.StripeAccountID
		}
		c.JSON(http.StatusOK, status)
	} else {
		c.JSON(http.StatusConflict, gin.H{"error": "Live Stripe onboarding unavailable", "liveBlocker": blocker})
	}
	return true
}

// CreateStripeConnectAccount creates (or reuses) a Connect account for the
// chef and returns a one-time onboarding URL. The chef opens that URL,
// finishes KYC on Stripe's hosted pages, and is redirected back.
//
// POST /chef/stripe/connect
// Body: { "country": "US" }   // ISO-3166 alpha-2, optional (defaults to chef's PayoutCountry)
func (h *StripeConnectHandler) CreateStripeConnectAccount(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)

	var req struct {
		Country string `json:"country"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	var chef models.ChefProfile
	if err := database.DB.Preload("User").Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Chef profile not found"})
		return
	}

	country := strings.ToUpper(strings.TrimSpace(chef.PayoutCountry))
	market, supported := markets.Lookup(country)
	requested := strings.ToUpper(strings.TrimSpace(req.Country))
	if (country != "AU" && country != "NZ") || !supported || market.PaymentProvider != models.PaymentProviderStripe || (requested != "" && requested != country) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Stripe onboarding must match your registered AU or NZ country", "code": "market_provider_mismatch"})
		return
	}

	if liveWorkspaceBlocked(c, &chef) {
		return
	}
	st := services.GetStripeFor(chef.Mode, chef.PayoutCountry)
	if st == nil || st.IsTestMode() != chef.IsTestMode() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured by platform admin"})
		return
	}

	// Reuse an existing Connect account if the chef has already started
	// onboarding — Stripe rejects a second "Create Account" on the same
	// chef anyway, so short-circuit here and just mint a fresh link.
	accountID := chef.StripeAccountID
	if accountID == "" {
		var acct *services.StripeConnectAccountResponse
		var err error
		if services.DirectStripeEnabled(country, chef.Mode) {
			acct, err = st.CreateDirectMerchant(c.Request.Context(), chef.ID.String(), country, chef.User.Email)
		} else {
			acct, err = st.CreateConnectAccount(&services.StripeConnectAccountRequest{
				Type:           "express",
				RequestPayTo:   country == "AU",
				IdempotencyKey: "fe3dr-chef-" + chef.ID.String() + "-" + models.NormalizeMode(chef.Mode) + "-" + country,
				Country:        country,
				Email:          chef.User.Email,
			})
		}
		if err != nil {
			log.Printf("Failed to create Stripe Connect account for chef %s: %v", chef.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create Connect account"})
			return
		}
		if acct.ID == "" || acct.Country != country {
			c.JSON(502, gin.H{"error": "Stripe account country mismatch"})
			return
		}
		accountID = acct.ID

		updates := map[string]any{"stripe_account_id": accountID}
		if chef.Mode != models.ChefModeLive || !services.DirectStripeEnabled(country, chef.Mode) {
			updates["payment_provider"] = models.PaymentProviderStripe
		}
		saved := database.DB.WithContext(c.Request.Context()).Model(&models.ChefProfile{}).
			Where("id = ? AND mode = ? AND payout_country = ? AND COALESCE(stripe_account_id, '') = ''", chef.ID, chef.Mode, chef.PayoutCountry).
			Updates(updates)
		if saved.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to save Stripe account"})
			return
		}
		if saved.RowsAffected != 1 {
			c.JSON(http.StatusConflict, gin.H{"error": "Kitchen changed. Refresh Stripe settings."})
			return
		}
	}

	link, err := st.CreateAccountLink(
		accountID,
		vendorPortalBaseURL()+"/settings?refresh=1",
		vendorPortalBaseURL()+"/settings?done=1",
	)
	if err != nil {
		log.Printf("Failed to create Stripe account link for chef %s: %v", chef.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate onboarding link"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"accountId":     accountID,
		"onboardingUrl": link.URL,
		"expiresAt":     link.ExpiresAt,
		"country":       country,
	})
}

// GetStripeConnectStatus fetches live capability state from Stripe and
// returns a compact status the vendor portal can render ("onboarding
// complete", "action required", "not started"). Also refreshes the cached
// `stripe_charges_enabled` / `stripe_payouts_enabled` flags on the chef
// profile so order creation's cached check stays current.
//
// GET /chef/stripe/status
func (h *StripeConnectHandler) GetStripeConnectStatus(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)

	var chef models.ChefProfile
	if err := database.DB.Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Chef profile not found"})
		return
	}

	if liveWorkspaceBlocked(c, &chef) {
		return
	}
	if chef.StripeAccountID == "" {
		c.JSON(http.StatusOK, gin.H{
			"directCharges":    services.DirectStripeEnabled(chef.PayoutCountry, chef.Mode),
			"liveAvailable":    c.Query("environment") == "live",
			"connected":        false,
			"accountId":        "",
			"chargesEnabled":   false,
			"payoutsEnabled":   false,
			"detailsSubmitted": false,
			"country":          chef.PayoutCountry,
			"paymentProvider":  chef.PaymentProvider,
		})
		return
	}

	st := services.GetStripeFor(chef.Mode, chef.PayoutCountry)
	if st == nil || st.IsTestMode() != chef.IsTestMode() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
		return
	}

	acct, err := st.FetchConnectAccount(chef.StripeAccountID)
	if err != nil {
		log.Printf("Failed to fetch Stripe account %s: %v", chef.StripeAccountID, err)
		c.JSON(http.StatusOK, gin.H{
			"liveAvailable":    c.Query("environment") == "live",
			"connected":        true,
			"accountId":        chef.StripeAccountID,
			"chargesEnabled":   chef.StripeChargesEnabled,
			"payoutsEnabled":   chef.StripePayoutsEnabled,
			"detailsSubmitted": false,
			"country":          chef.PayoutCountry,
			"paymentProvider":  chef.PaymentProvider,
			"directCharges":    services.DirectStripeEnabled(chef.PayoutCountry, chef.Mode),
			"warning":          "Stripe API unreachable — showing cached status",
		})
		return
	}

	// Keep the cached flags in sync so CreateOrderPayment can trust them
	// without making a Stripe call on every order.
	database.DB.Model(&chef).Updates(map[string]interface{}{
		"stripe_charges_enabled": acct.Charges,
		"stripe_payouts_enabled": acct.Payouts,
	})

	c.JSON(http.StatusOK, gin.H{
		"liveAvailable":    c.Query("environment") == "live",
		"connected":        true,
		"accountId":        acct.ID,
		"chargesEnabled":   acct.Charges,
		"payToCapability":  acct.Capabilities.PayTo,
		"payoutsEnabled":   acct.Payouts,
		"detailsSubmitted": acct.Details,
		"directCharges": services.DirectStripeEnabled(chef.PayoutCountry, chef.Mode),
		"directReady": acct.DirectReady(chef.StripeAccountID, chef.PayoutCountry),
		"country":          acct.Country,
		"paymentProvider":  chef.PaymentProvider,
	})
}

// RefreshStripeOnboardingLink mints a new account-link URL for a chef who
// already has an account but needs to resume onboarding (e.g. Stripe
// flagged extra verification). Separate endpoint so the vendor-portal
// doesn't have to POST the connect-creation endpoint just to re-link.
//
// POST /chef/stripe/onboarding-link
func (h *StripeConnectHandler) RefreshStripeOnboardingLink(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)

	var chef models.ChefProfile
	if err := database.DB.Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Chef profile not found"})
		return
	}
	if liveWorkspaceBlocked(c, &chef) {
		return
	}
	if chef.StripeAccountID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No Stripe account — call /chef/stripe/connect first"})
		return
	}

	st := services.GetStripeFor(chef.Mode, chef.PayoutCountry)
	if st == nil || st.IsTestMode() != chef.IsTestMode() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
		return
	}

	link, err := st.CreateAccountLink(
		chef.StripeAccountID,
		vendorPortalBaseURL()+"/settings?refresh=1",
		vendorPortalBaseURL()+"/settings?done=1",
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate onboarding link"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"onboardingUrl": link.URL,
		"expiresAt":     link.ExpiresAt,
	})
}

// deliveryPortalBaseURL mirrors vendorPortalBaseURL for drivers.
func deliveryPortalBaseURL() string {
	if v := os.Getenv("DELIVERY_PORTAL_BASE_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://delivery.fe3dr.com"
}

// CreateDriverStripeAccount is the driver-facing mirror of
// CreateStripeConnectAccount. Drivers onboard via Stripe Connect Express,
// KYC is done on Stripe's hosted pages. Driver delivery earnings are paid
// out of the platform balance via stripe Transfers once each order is
// confirmed delivered (see HandleDriverPayoutOnDelivery below).
//
// POST /delivery/stripe/connect
func (h *StripeConnectHandler) CreateDriverStripeAccount(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var req struct {
		Country string `json:"country"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	var driver models.DeliveryPartner
	if err := database.DB.Preload("User").Where("user_id = ?", userID).First(&driver).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Driver profile not found"})
		return
	}

	country := strings.ToUpper(strings.TrimSpace(driver.PayoutCountry))
	market, supported := markets.Lookup(country)
	requested := strings.ToUpper(strings.TrimSpace(req.Country))
	if !supported || market.PaymentProvider != models.PaymentProviderStripe || (requested != "" && requested != country) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Stripe onboarding must match your registered AU or NZ country", "code": "market_provider_mismatch"})
		return
	}

	st := services.GetStripeFor(models.ChefModeLive, driver.PayoutCountry)
	if st == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured by platform admin"})
		return
	}

	accountID := driver.StripeAccountID
	if accountID == "" {
		acct, err := st.CreateConnectAccount(&services.StripeConnectAccountRequest{
			Type:           "express",
			IdempotencyKey: "fe3dr-driver-" + driver.ID.String() + "-" + country,
			Country:        country,
			Email:          driver.User.Email,
		})
		if err != nil {
			log.Printf("Failed to create Stripe Connect account for driver %s: %v", driver.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create Connect account"})
			return
		}
		if acct.ID == "" || acct.Country != country {
			c.JSON(502, gin.H{"error": "Stripe account country mismatch"})
			return
		}
		accountID = acct.ID

		if err := database.DB.WithContext(c.Request.Context()).Model(&models.DeliveryPartner{}).Where("id = ?", driver.ID).Updates(map[string]interface{}{
			"stripe_account_id": accountID,
			"payment_provider":  models.PaymentProviderStripe,
		}).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to save Stripe account"})
			return
		}
	}

	link, err := st.CreateAccountLink(
		accountID,
		deliveryPortalBaseURL()+driverStripeReturnPath(&driver)+"?refresh=1",
		deliveryPortalBaseURL()+driverStripeReturnPath(&driver)+"?done=1",
	)
	if err != nil {
		log.Printf("Failed to create Stripe account link for driver %s: %v", driver.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate onboarding link"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"accountId":     accountID,
		"onboardingUrl": link.URL,
		"expiresAt":     link.ExpiresAt,
		"country":       country,
	})
}

// GetDriverStripeStatus — driver counterpart of GetStripeConnectStatus.
// GET /delivery/stripe/status
func (h *StripeConnectHandler) GetDriverStripeStatus(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var driver models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&driver).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Driver profile not found"})
		return
	}

	if driver.StripeAccountID == "" {
		c.JSON(http.StatusOK, gin.H{
			"connected":        false,
			"accountId":        "",
			"chargesEnabled":   false,
			"payoutsEnabled":   false,
			"detailsSubmitted": false,
			"country":          driver.PayoutCountry,
			"paymentProvider":  driver.PaymentProvider,
		})
		return
	}

	st := services.GetStripeFor(models.ChefModeLive, driver.PayoutCountry)
	if st == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
		return
	}

	acct, err := st.FetchConnectAccount(driver.StripeAccountID)
	if err != nil {
		log.Printf("Failed to fetch Stripe account %s: %v", driver.StripeAccountID, err)
		c.JSON(http.StatusOK, gin.H{
			"connected":        true,
			"accountId":        driver.StripeAccountID,
			"chargesEnabled":   driver.StripeChargesEnabled,
			"payoutsEnabled":   driver.StripePayoutsEnabled,
			"detailsSubmitted": false,
			"country":          driver.PayoutCountry,
			"paymentProvider":  driver.PaymentProvider,
			"warning":          "Stripe API unreachable — showing cached status",
		})
		return
	}

	if acct.ID != driver.StripeAccountID || acct.Country != driver.PayoutCountry {
		c.JSON(502, gin.H{"error": "Stripe account country mismatch"})
		return
	}

	database.DB.Model(&driver).Updates(map[string]interface{}{
		"stripe_charges_enabled": acct.Charges,
		"stripe_payouts_enabled": acct.Payouts,
	})

	c.JSON(http.StatusOK, gin.H{
		"connected":        true,
		"accountId":        acct.ID,
		"chargesEnabled":   acct.Charges,
		"payoutsEnabled":   acct.Payouts,
		"detailsSubmitted": acct.Details,
		"country":          acct.Country,
		"paymentProvider":  driver.PaymentProvider,
	})
}

// RefreshDriverOnboardingLink — driver counterpart of chef version.
// POST /delivery/stripe/onboarding-link
func (h *StripeConnectHandler) RefreshDriverOnboardingLink(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var driver models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&driver).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Driver profile not found"})
		return
	}
	if driver.StripeAccountID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No Stripe account — call /delivery/stripe/connect first"})
		return
	}

	st := services.GetStripeFor(models.ChefModeLive, driver.PayoutCountry)
	if st == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
		return
	}

	link, err := st.CreateAccountLink(
		driver.StripeAccountID,
		deliveryPortalBaseURL()+driverStripeReturnPath(&driver)+"?refresh=1",
		deliveryPortalBaseURL()+driverStripeReturnPath(&driver)+"?done=1",
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate onboarding link"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"onboardingUrl": link.URL,
		"expiresAt":     link.ExpiresAt,
	})
}

// SetPaymentProvider retains the compatibility endpoint while enforcing country policy.
// PUT /chef/payment-provider
// Body: { "provider": "stripe" | "cashfree" }
func (h *StripeConnectHandler) SetPaymentProvider(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)

	var req struct {
		Provider string `json:"provider" binding:"required"`
		Standalone bool `json:"standalone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Provider = strings.ToLower(req.Provider)
	// Validated strictly (no coercion): silently folding a typo to a default would
	// hide a misconfiguration the operator needs to see.
	if !models.IsSelectableChefProvider(req.Provider) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "provider must be one of 'cashfree' or 'stripe'",
		})
		return
	}

	var chef models.ChefProfile
	if err := database.DB.Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Chef profile not found"})
		return
	}

	country := strings.ToUpper(strings.TrimSpace(chef.PayoutCountry))
	if country == "" {
		country = "IN"
	}
	market, supported := markets.Lookup(country)
	if !supported || req.Provider != market.PaymentProvider {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Payment provider is determined by your registered country", "code": "market_provider_mismatch"})
		return
	}
	if req.Standalone && req.Provider == models.PaymentProviderStripe {
		kitchenStripeWorkspace(c, &chef, true)
		return
	}
	if liveWorkspaceBlocked(c, &chef) {
		return
	}
	if req.Provider == models.PaymentProviderStripe && chef.StripeAccountID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Complete Stripe onboarding before switching to Stripe"})
		return
	}
	// Cashfree deliberately has NO account-onboarding precondition. It captures to
	// the platform merchant account and splits nothing at the gateway, so there is
	// no per-chef payee to register first — the chef's money is settled through the
	// statement/payout path. Requiring a linked account here would block the
	// provider from ever being selectable.
	//
	if req.Provider == models.PaymentProviderCashfree {
		if services.GetCashfreeFor(chef.Mode) == nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Cashfree is not configured for this mode yet — ask an admin to add the keys in Admin → Settings → Payment Gateway",
			})
			return
		}
	}

	update := database.DB.WithContext(c.Request.Context()).Model(&chef)
	if req.Provider == models.PaymentProviderStripe && (c.Query("environment") == "live" ||
		(chef.Mode == models.ChefModeLive && services.DirectStripeEnabled(country, chef.Mode))) {
		st := services.GetStripeFor(chef.Mode, country)
		if st == nil || st.IsTestMode() || !strings.HasPrefix(st.GetPublishableKey(), "pk_live_") ||
			!services.DirectWebhookConfigured(country, chef.Mode) || !services.ValidStripeAccount(chef.StripeAccountID) {
			c.JSON(http.StatusConflict, gin.H{"error": "Live Stripe configuration unavailable"})
			return
		}
		acct, err := st.FetchConnectAccount(chef.StripeAccountID)
		if err != nil || !acct.DirectReady(chef.StripeAccountID, country) || !acct.Details {
			c.JSON(http.StatusConflict, gin.H{"error": "Complete Stripe verification before activation"})
			return
		}
		update = update.Where("mode = ? AND payout_country = ? AND stripe_account_id = ?", chef.Mode, country, chef.StripeAccountID)
	}
	saved := update.Update("payment_provider", req.Provider)
	if saved.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to save payment provider"})
		return
	}
	if saved.RowsAffected != 1 {
		c.JSON(http.StatusConflict, gin.H{"error": "Refresh payment settings before activation"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"paymentProvider": req.Provider,
	})
}

func driverStripeReturnPath(driver *models.DeliveryPartner) string {
	if !driver.OnboardingComplete {
		return "/onboarding"
	}
	return "/settings"
}
