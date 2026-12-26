package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// PracticePayment has no caller-supplied payment method, return URL or key.
// Replaying the same test uses Stripe's idempotency key for this account.
func (c *StripeClient) PracticePayment(ctx context.Context, account, currency string, amount int) (*StripePaymentIntent, error) {
	if c == nil || !c.IsTestMode() || account == "" || (currency != "AUD" && currency != "NZD") || amount != 1250 {
		return nil, errors.New("invalid practice payment")
	}
	form := url.Values{
		"amount": {strconv.Itoa(amount)},
		"currency": {strings.ToLower(currency)},
		"on_behalf_of": {account},
		"transfer_data[destination]": {account},
		"payment_method_types[]": {"card"},
		"payment_method": {"pm_card_visa"},
		"confirm": {"true"},
		"description": {"Fe3dr practice order - one sample meal"},
	}
	raw, err := c.doFormRequestContext(ctx, "POST", "/payment_intents", form, "fe3dr-practice-v1-"+account)
	if err != nil {
		return nil, err
	}
	var pi StripePaymentIntent
	if err := json.Unmarshal(raw, &pi); err != nil {
		return nil, err
	}
	return &pi, nil
}
