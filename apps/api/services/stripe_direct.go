package services

import (
	"os"
	"strings"

	"github.com/homechef/api/models"
)

// Only new orders read the rollout switch. Never re-evaluate it for a refund.
func DirectStripeEnabled(country, mode string) bool {
	if (country != "AU" && country != "NZ") || (mode != models.ChefModeTest && mode != models.ChefModeLive) {
		return false
	}
	return os.Getenv("STRIPE_"+country+"_"+strings.ToUpper(mode)+"_DIRECT_CHARGES") == "true"
}

func ValidStripeAccount(id string) bool {
	if !strings.HasPrefix(id, "acct_") || len(id) <= 5 || len(id) > 100 {
		return false
	}
	for _, r := range id[5:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// ForOrder returns an isolated copy. A shared market client must never retain a vendor.
func (c *StripeClient) ForOrder(order *models.Order) *StripeClient {
	if c == nil || order == nil {
		return nil
	}
	account := order.StripeDirectAccount
	if account != "" && (!ValidStripeAccount(account) || (order.Currency != "AUD" && order.Currency != "NZD")) {
		return nil
	}
	scoped := *c
	scoped.connectedAccount = account
	return &scoped
}

func StripeForOrder(order *models.Order) *StripeClient {
	return GetStripeFor(order.Mode, StripeMarketForCurrency(order.Currency)).ForOrder(order)
}

func (a *StripeConnectAccountResponse) DirectReady(account, country string) bool {
	return a != nil && a.ID == account && a.Country == country && a.Charges && a.Payouts &&
		a.Controller.Dashboard.Type == "full" && a.Controller.Fees.Payer == "account" && a.Controller.Losses.Payments == "stripe"
}

func DirectWebhookConfigured(country, mode string) bool {
	return strings.HasPrefix(os.Getenv("STRIPE_"+country+"_"+strings.ToUpper(mode)+"_CONNECT_WEBHOOK_SECRET"), "whsec_")
}

// Connect destinations have a different endpoint secret from platform events.
func VerifyConnectSignature(mode, market string, body []byte, signature string) bool {
	if (market != "AU" && market != "NZ") || (mode != models.ChefModeLive && mode != models.ChefModeTest) {
		return false
	}
	secret := os.Getenv("STRIPE_" + market + "_" + strings.ToUpper(mode) + "_CONNECT_WEBHOOK_SECRET")
	return strings.HasPrefix(secret, "whsec_") && (&StripeClient{webhookSecret: secret}).verifyWebhookSignature(body, signature)
}
