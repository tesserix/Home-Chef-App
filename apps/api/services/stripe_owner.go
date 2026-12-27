package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

func OwnerStripeAvailable(id uuid.UUID, country string) bool {
	return id != uuid.Nil && !KitchenBound(id) && (country == "AU" || country == "NZ") &&
		os.Getenv("STRIPE_OWNER_SETUP") == "true"
}

func OwnerStripeReady(id uuid.UUID, country string) bool {
	_, err := stripeVault()
	return OwnerStripeAvailable(id, country) && err == nil && !SecretWritesPaused()
}

func ownerScope(id uuid.UUID, country string) string {
	return vendorStripeScope(id, country, "live", "standalone")
}

// The scope and account are authenticated by the vault. Historical orders
// retain their credential even if enrollment is later paused.
func ownerClient(db *gorm.DB, id uuid.UUID, country string) *StripeClient {
	if db == nil || id == uuid.Nil || KitchenBound(id) || (country != "AU" && country != "NZ") {
		return nil
	}
	keys, found, err := readStripeBundle(db, ownerScope(id, country))
	if err != nil || !found || !ValidStripeAccount(keys.KeyID) || !validOwnerKeys(keys) {
		return nil
	}
	return &StripeClient{connectedAccount: merchantPrefix + keys.KeyID, secretKey: keys.SecretKey,
		publishableKey: keys.PublishableKey, webhookSecret: keys.WebhookSecret}
}

func MerchantClient(id uuid.UUID, country, route string) *StripeClient {
	if !IsKitchenRoute(route) {
		return nil
	}
	if KitchenBound(id) {
		if country != KitchenMarket() {
			return nil
		}
		return kitchenStripe(id, route)
	}
	client := ownerClient(database.DB, id, country)
	if client == nil || client.connectedAccount != route {
		return nil
	}
	return client
}

var ownerToken = regexp.MustCompile("^[a-zA-Z0-9]{16,512}$")

func validOwnerKeys(keys config.StripeCredentials) bool {
	for prefix, value := range map[string]string{"rk_live_": keys.SecretKey, "pk_live_": keys.PublishableKey, "whsec_": keys.WebhookSecret} {
		if !strings.HasPrefix(value, prefix) || !ownerToken.MatchString(strings.TrimPrefix(value, prefix)) {
			return false
		}
	}
	return true
}

func VerifyOwnerKeys(ctx context.Context, keys config.StripeCredentials, country string) bool {
	if !validOwnerKeys(keys) || !ValidStripeAccount(keys.KeyID) || keys.KeyID == os.Getenv("STRIPE_KITCHEN_ACCOUNT") {
		return false
	}
	st := &StripeClient{secretKey: keys.SecretKey}
	return merchantAccountStatus(ctx, st, merchantPrefix+keys.KeyID, country) == ""
}

func SaveOwnerKeys(db *gorm.DB, id uuid.UUID, country string, keys config.StripeCredentials) error {
	scope := ownerScope(id, country)
	if !OwnerStripeReady(id, country) || !validOwnerKeys(keys) || !ValidStripeAccount(keys.KeyID) {
		return errStripeVault
	}
	if _, found, err := readStripeBundle(db, scope); found || err != nil {
		return errStripeVault
	}
	return writeStripeBundle(db, scope, "live", keys)
}

// A vendor knows its signing secret. Retrieve the canonical Stripe event
// before trusting the payload for payment, dispute or refund transitions.
var ownerEventID = regexp.MustCompile("^evt_[A-Za-z0-9]{1,128}$")

func OwnerStripeEvent(ctx context.Context, id uuid.UUID, market string, body []byte, signature string) (string, []byte, error) {
	st := ownerClient(database.DB.WithContext(ctx), id, market)
	if st == nil || !st.verifyWebhookSignature(body, signature) {
		return "", nil, nil
	}
	var event struct{ ID string `json:"id"` }
	if json.Unmarshal(body, &event) != nil || !ownerEventID.MatchString(event.ID) {
		return "", nil, nil
	}
	raw, err := st.doFormRequestContext(ctx, http.MethodGet, "/events/"+event.ID, nil, "")
	var actual struct{ ID string `json:"id"` }
	if err != nil || json.Unmarshal(raw, &actual) != nil || actual.ID != event.ID {
		return "", nil, errStripeVault
	}
	return st.connectedAccount, raw, nil
}

func OwnerRoute(account string) string {
	if !ValidStripeAccount(account) { return "" }
	return merchantPrefix + account
}

func OwnerRouteMatches(db *gorm.DB, id uuid.UUID, country, route string) bool {
	client := ownerClient(db, id, country)
	return client != nil && route == client.connectedAccount
}

func OwnerProfileEligible(chef *models.ChefProfile) bool {
	return OwnerStripeReady(chef.ID, chef.PayoutCountry) && chef.Mode == models.ChefModeLive &&
		chef.IsVerified && (chef.StripeAccountID == "" || ValidStripeAccount(chef.StripeAccountID))
}

// Report only booleans for deployment verification. Never log account IDs,
// credential data, device details or customer orders.
func StripeOwnerReadiness(db *gorm.DB) string {
	id, _ := uuid.Parse(os.Getenv("STRIPE_KITCHEN_ID"))
	route := KitchenRoute(id)
	_, vaultErr := stripeVault()
	var matches int64
	bound := route != "" && db.Model(&models.ChefProfile{}).
		Where("id=? AND stripe_account_id=? AND is_verified AND mode='live' AND payment_provider='stripe' AND payout_country=? AND stripe_charges_enabled AND stripe_payouts_enabled", id, route, KitchenMarket()).
		Count(&matches).Error == nil && matches == 1
	return fmt.Sprintf("table=%t vault=%t dedicated_bound=%t au=%t nz=%t",
		db.Migrator().HasTable(&models.StripeCredential{}), vaultErr == nil, bound,
		vaultErr == nil && !SecretWritesPaused() && PaymentProviderActive(db, "AU", "stripe"),
		vaultErr == nil && !SecretWritesPaused() && PaymentProviderActive(db, "NZ", "stripe"))
}
