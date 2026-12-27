package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/homechef/api/models"
)

// HasDirectReceipt is local only. Never fan out to Stripe for an order list.
func HasDirectReceipt(o *models.Order) bool {
	return o.PaymentProvider == models.PaymentProviderStripe && o.StripeDirectAccount != "" &&
		StripeMarketForCurrency(o.Currency) != "" && strings.HasPrefix(o.StripePaymentIntentID, "pi_") &&
		(o.PaymentStatus == models.PaymentCompleted || o.PaymentStatus == models.PaymentRefunded)
}

func DirectReceipt(ctx context.Context, o *models.Order) *models.StripeReceipt {
	if !HasDirectReceipt(o) {
		return nil
	}
	client := StripeForOrder(o)
	if client == nil || client.connectedAccount != o.StripeDirectAccount {
		return &models.StripeReceipt{Status: "unavailable"}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	path := "/payment_intents/" + url.PathEscape(o.StripePaymentIntentID) + "?expand%5B%5D=latest_charge.balance_transaction"
	raw, err := client.doFormRequestContext(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return &models.StripeReceipt{Status: "unavailable"}
	}
	return parseStripeReceipt(o, raw)
}

// The original charge excludes later refunds, disputes and bank payouts.
// Stripe may return a succeeded intent before it creates the balance transaction.
func parseStripeReceipt(o *models.Order, raw []byte) *models.StripeReceipt {
	unavailable := &models.StripeReceipt{Status: "unavailable"}
	var expanded struct {
		StripePaymentIntent
		Charge struct {
			ID            string `json:"id"`
			PaymentIntent string `json:"payment_intent"`
			Balance       *struct {
				Source   string
				Currency string
				Amount   int
				Fee      *int
				Net      *int
			} `json:"balance_transaction"`
		} `json:"latest_charge"`
	}
	if json.Unmarshal(raw, &expanded) != nil {
		return unavailable
	}
	expanded.AccountContext = o.StripeDirectAccount
	charge := expanded.Charge
	if ValidateStripeOrderPayment(o, &expanded.StripePaymentIntent) != nil ||
		charge.ID == "" || charge.PaymentIntent != expanded.ID {
		return unavailable
	}
	result := &models.StripeReceipt{Status: "pending", Gross: FromMinor(expanded.AmountReceived, o.Currency)}
	tx := charge.Balance
	if tx == nil {
		return result
	}
	if tx.Source != charge.ID || !strings.EqualFold(tx.Currency, o.Currency) ||
		tx.Amount != expanded.AmountReceived || tx.Fee == nil || tx.Net == nil ||
		*tx.Fee < 0 || tx.Amount-*tx.Fee != *tx.Net {
		return unavailable
	}
	fee, net := FromMinor(*tx.Fee, o.Currency), FromMinor(*tx.Net, o.Currency)
	result.Status, result.Fee, result.Net = "confirmed", &fee, &net
	return result
}
