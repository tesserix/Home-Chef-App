package services

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
)

// The prefix makes the signed merchant route distinct from Connect even when
// both integrations reference the same Stripe account. Never send it to Stripe.
const merchantPrefix = "merchant:"

func IsKitchenRoute(route string) bool { return strings.HasPrefix(route, merchantPrefix) }

func KitchenMarket() string {
	market := os.Getenv("STRIPE_KITCHEN_COUNTRY")
	if market == "AU" || market == "NZ" {
		return market
	}
	return ""
}

func KitchenBound(id uuid.UUID) bool {
	return id != uuid.Nil && id.String() == os.Getenv("STRIPE_KITCHEN_ID")
}

func KitchenRoute(id uuid.UUID) string {
	account := os.Getenv("STRIPE_KITCHEN_ACCOUNT")
	if !KitchenBound(id) || KitchenMarket() == "" || !ValidStripeAccount(account) {
		return ""
	}
	return merchantPrefix + account
}

func StripeSDKAccount(order *models.Order) string {
	if IsKitchenRoute(order.StripeDirectAccount) {
		return ""
	}
	return order.StripeDirectAccount
}

func KitchenDirect(chef *models.ChefProfile) bool {
	return (KitchenBound(chef.ID) && chef.Mode == models.ChefModeLive) || IsKitchenRoute(chef.StripeAccountID) || DirectStripeEnabled(chef.PayoutCountry, chef.Mode)
}

func kitchenStripe(id uuid.UUID, route string) *StripeClient {
	if route == "" || route != KitchenRoute(id) {
		return nil
	}
	st := &StripeClient{
		connectedAccount: route,
		secretKey:        os.Getenv("STRIPE_KITCHEN_SECRET"),
		publishableKey:   os.Getenv("STRIPE_KITCHEN_PUBLIC"),
		webhookSecret:    os.Getenv("STRIPE_KITCHEN_WEBHOOK"),
	}
	if !strings.HasPrefix(st.secretKey, "rk_live_") || !strings.HasPrefix(st.publishableKey, "pk_live_") {
		return nil
	}
	return st
}

// Only the authenticated kitchen and server configuration select an account.
// Recheck ownership and capabilities before a new reservation or intent.
func KitchenStripeStatus(ctx context.Context, chef *models.ChefProfile) string {
	route := KitchenRoute(chef.ID)
	if !KitchenBound(chef.ID) {
		route = chef.StripeAccountID
	}
	if chef.Mode != models.ChefModeLive || !chef.IsVerified || route == "" ||
		(chef.StripeAccountID != "" && chef.StripeAccountID != route) {
		return "merchant_mismatch"
	}
	st := MerchantClient(chef.ID, chef.PayoutCountry, route)
	if st == nil {
		return "credentials_pending"
	}
	if !strings.HasPrefix(st.webhookSecret, "whsec_") {
		return "webhook_pending"
	}
	return merchantAccountStatus(ctx, st, route, chef.PayoutCountry)
}

func merchantAccountStatus(ctx context.Context, st *StripeClient, route, country string) string {
	raw, err := st.doFormRequestContext(ctx, http.MethodGet, "/account", nil, "")
	var account struct {
		StripeConnectAccountResponse
		Currency string `json:"default_currency"`
	}
	if err != nil || json.Unmarshal(raw, &account) != nil || merchantPrefix+account.ID != route ||
		account.Country != country || account.Currency != CurrencyForCountry(country) || !account.Details || !account.Charges || !account.Payouts {
		return "merchant_unavailable"
	}
	return ""
}

func AuthenticateKitchenEvent(market string, body []byte, signature string) string {
	if market == "" || market != KitchenMarket() {
		return ""
	}
	id, err := uuid.Parse(os.Getenv("STRIPE_KITCHEN_ID"))
	if err != nil {
		return ""
	}
	route := KitchenRoute(id)
	st := kitchenStripe(id, route)
	if st == nil || !strings.HasPrefix(st.webhookSecret, "whsec_") || !st.verifyWebhookSignature(body, signature) {
		return ""
	}
	return route
}
