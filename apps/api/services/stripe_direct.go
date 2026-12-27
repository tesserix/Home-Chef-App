package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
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
	if order == nil || (order.StripeDirectAccount != "" && order.Mode != models.ChefModeTest && order.Mode != models.ChefModeLive) {
		return nil
	}
	if IsKitchenRoute(order.StripeDirectAccount) {
		if (order.Currency != "AUD" && order.Currency != "NZD") || order.Mode != models.ChefModeLive {
			return nil
		}
		return MerchantClient(order.ChefID, StripeMarketForCurrency(order.Currency), order.StripeDirectAccount)
	}
	client := GetStripeFor(order.Mode, StripeMarketForCurrency(order.Currency)).ForOrder(order)
	if order.StripeDirectAccount != "" && client != nil && client.IsTestMode() != (order.Mode == models.ChefModeTest) {
		return nil
	}
	return client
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

// MerchantRefundTotal includes Dashboard refunds, which have no local command.
// Re-read Stripe so duplicate and out-of-order events cannot add money twice.
func (c *StripeClient) MerchantRefundTotal(ctx context.Context, order *models.Order) (int, string, error) {
	invalid := errors.New("unverified merchant refund")
	if c == nil || c.connectedAccount == "" || c.connectedAccount != order.StripeDirectAccount ||
		order.StripePaymentIntentID == "" || c.IsTestMode() != (order.Mode == models.ChefModeTest) {
		return 0, "", invalid
	}
	query := url.Values{"payment_intent": {order.StripePaymentIntentID}, "limit": {"100"}}
	total, latest := 0, ""
	for {
		raw, err := c.doFormRequestContext(ctx, "GET", "/refunds?"+query.Encode(), nil, "")
		if err != nil {
			return 0, "", err
		}
		var page struct {
			Data []StripeRefund `json:"data"`
			More bool           `json:"has_more"`
		}
		if json.Unmarshal(raw, &page) != nil || page.Data == nil {
			return 0, "", invalid
		}
		for _, refund := range page.Data {
			if refund.ID == "" || refund.PaymentIntent != order.StripePaymentIntentID ||
				!strings.EqualFold(refund.Currency, order.Currency) || refund.Amount <= 0 {
				return 0, "", invalid
			}
			if refund.Status == "succeeded" {
				if latest == "" {
					latest = refund.ID
				}
				total += refund.Amount
				if total > ToMinor(order.Total, order.Currency) {
					return 0, "", invalid
				}
			}
		}
		if !page.More {
			return total, latest, nil
		}
		if len(page.Data) == 0 || page.Data[len(page.Data)-1].ID == query.Get("starting_after") {
			return 0, "", invalid
		}
		query.Set("starting_after", page.Data[len(page.Data)-1].ID)
	}
}

func DirectMerchantReady(chef *models.ChefProfile) bool {
	if chef.Mode == models.ChefModeLive && chef.PaymentProvider != models.PaymentProviderStripe {
		return false
	}
	if IsKitchenRoute(chef.StripeAccountID) {
		return chef.PaymentProvider == models.PaymentProviderStripe && KitchenStripeStatus(context.Background(), chef) == ""
	}
	if !ValidStripeAccount(chef.StripeAccountID) || !DirectWebhookConfigured(chef.PayoutCountry, chef.Mode) {
		return false
	}
	client := GetStripeFor(chef.Mode, chef.PayoutCountry)
	if client == nil || client.IsTestMode() != chef.IsTestMode() || client.GetPublishableKey() == "" {
		return false
	}
	account, err := client.FetchConnectAccount(chef.StripeAccountID)
	return err == nil && account.DirectReady(chef.StripeAccountID, chef.PayoutCountry) &&
		(chef.Mode == models.ChefModeTest || account.Details)
}
