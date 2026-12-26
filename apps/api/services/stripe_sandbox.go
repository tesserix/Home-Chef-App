package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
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
	if c.connectedAccount != "" {
		if c.connectedAccount != account {
			return nil, errors.New("wrong practice merchant")
		}
		form.Del("on_behalf_of")
		form.Del("transfer_data[destination]")
	}
	raw, err := c.doFormRequestContext(ctx, "POST", "/payment_intents", form, "fe3dr-practice-v1-"+account)
	if err != nil {
		return nil, err
	}
	var pi StripePaymentIntent
	if err := json.Unmarshal(raw, &pi); err != nil {
		return nil, err
	}
	pi.AccountContext = c.connectedAccount
	return &pi, nil
}

// CreatePracticeAccount uses Accounts v2 for new Connect platforms. The
// recipient needs a contact address even in test mode. Never send owner PII.
func (c *StripeClient) CreatePracticeAccount(ctx context.Context, chef, country string) (*StripeConnectAccountResponse, error) {
	invalid := errors.New("cannot create Stripe practice account")
	if c == nil || !c.IsTestMode() || chef == "" || (country != "AU" && country != "NZ") {
		return nil, invalid
	}
	type object = map[string]any
	body, err := json.Marshal(object{
		"contact_email": "sandbox+" + chef + "-" + strings.ToLower(country) + "@example.com",
		"dashboard":     "express",
		"identity":      object{"country": country, "entity_type": "individual"},
		"defaults":      object{"responsibilities": object{"fees_collector": "application", "losses_collector": "application"}},
		"configuration": object{
			"merchant":  object{"capabilities": object{"card_payments": object{"requested": true}}},
			"recipient": object{"capabilities": object{"stripe_balance": object{"stripe_transfers": object{"requested": true}}}},
		},
		"include": []string{"identity"},
	})
	if err != nil {
		return nil, invalid
	}
	return c.createMerchant(ctx, body, country, "fe3dr-practice-"+chef+"-"+country)
}

func (c *StripeClient) CreateDirectMerchant(ctx context.Context, chef, country, email string) (*StripeConnectAccountResponse, error) {
	if c == nil || chef == "" || (country != "AU" && country != "NZ") || email == "" {
		return nil, errors.New("invalid Stripe merchant")
	}
	mode := "live"
	if c.IsTestMode() {
		mode = "test"
		email = "direct+" + chef + "-" + strings.ToLower(country) + "@example.com"
	}
	type object = map[string]any
	body, err := json.Marshal(object{
		"contact_email": email,
		"dashboard": "full",
		"identity": object{"country": country},
		"defaults": object{"responsibilities": object{"fees_collector": "stripe", "losses_collector": "stripe"}},
		"configuration": object{"merchant": object{"capabilities": object{"card_payments": object{"requested":true}}}},
		"include": []string{"identity"},
	})
	if err != nil {
		return nil, err
	}
	return c.createMerchant(ctx, body, country, "fe3dr-direct-"+mode+"-"+chef+"-"+country)
}

func (c *StripeClient) createMerchant(ctx context.Context, body []byte, country, key string) (*StripeConnectAccountResponse, error) {
	invalid := errors.New("cannot create Stripe merchant")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v2/core/accounts", bytes.NewReader(body))
	if err != nil {
		return nil, invalid
	}
	req.Header.Set("Authorization", "Bearer "+c.secretKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Version", "2026-12-16.endive")
	req.Header.Set("Idempotency-Key", key)
	client := c.httpClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, invalid
	}
	defer resp.Body.Close()
	var account struct {
		ID       string `json:"id"`
		Livemode *bool  `json:"livemode"`
		Identity struct {
			Country string `json:"country"`
		} `json:"identity"`
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 ||
		json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&account) != nil ||
		account.Livemode == nil || *account.Livemode == c.IsTestMode() || !strings.HasPrefix(account.ID, "acct_") || account.Identity.Country != country {
		return nil, invalid
	}
	return &StripeConnectAccountResponse{ID: account.ID, Country: country}, nil
}
