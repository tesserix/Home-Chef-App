package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homechef/api/services/payments"
)

func stripeGatewayFixture(reply string, form *url.Values, key *string) *StripeGateway {
	return NewStripeGateway(&StripeClient{secretKey: "sk_test_fixture", webhookSecret: "whsec", httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil && form != nil {
			b, _ := io.ReadAll(r.Body)
			*form, _ = url.ParseQuery(string(b))
			*key = r.Header.Get("Idempotency-Key")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}})
}

func TestStripeGatewayCreatesDestinationCharge(t *testing.T) {
	var form url.Values
	var key string
	g := stripeGatewayFixture(`{"id":"pi_1","amount":12520,"currency":"aud","status":"requires_payment_method","client_secret":"cs"}`, &form, &key)
	p, err := g.CreatePayment(context.Background(), payments.CreateRequest{OrderID: "o1", Merchant: "acct_1", Amount: payments.Money{Amount: 12520, Currency: "AUD"}, PlatformFee: 900, IdempotencyKey: "idem"})
	if err != nil || p.ID != "pi_1" || p.ClientToken != "cs" || p.Status != payments.StatusAwaitingPayment || p.Amount.Currency != "AUD" {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
	if key != "idem" || form.Get("transfer_data[destination]") != "acct_1" || form.Get("application_fee_amount") != "900" || form.Get("metadata[order_id]") != "o1" {
		t.Fatalf("key = %q form = %v", key, form)
	}
}

func TestStripeGatewayRefundReversesTransfer(t *testing.T) {
	var form url.Values
	var key string
	g := stripeGatewayFixture(`{"id":"re_1","amount":500,"currency":"aud","payment_intent":"pi_1","status":"requires_action"}`, &form, &key)
	r, err := g.Refund(context.Background(), payments.RefundRequest{PaymentID: "pi_1", Amount: payments.Money{Amount: 500, Currency: "AUD"}, IdempotencyKey: "idem"})
	if err != nil || r.ID != "re_1" || r.PaymentID != "pi_1" || r.Status != payments.RefundPending {
		t.Fatalf("r = %+v, err = %v", r, err)
	}
	if key != "idem" || form.Get("reverse_transfer") != "true" || form.Get("refund_application_fee") != "true" || form.Get("amount") != "500" {
		t.Fatalf("key = %q form = %v", key, form)
	}
}

func TestStripeGatewayRejectsUnknownStatus(t *testing.T) {
	g := stripeGatewayFixture(`{"id":"pi_1","status":"brand_new"}`, nil, nil)
	if _, err := g.GetPayment(context.Background(), "pi_1"); err == nil {
		t.Fatal("unknown status must be an error")
	}
}

func TestStripeGatewayParseWebhook(t *testing.T) {
	g := stripeGatewayFixture("", nil, nil)
	sign := func(body string) http.Header {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte("whsec"))
		mac.Write([]byte(ts + "." + body))
		return http.Header{"Stripe-Signature": {"t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))}}
	}
	for body, want := range map[string]payments.Event{
		`{"id":"evt_1","type":"payment_intent.succeeded","data":{"object":{"id":"pi_1"}}}`:                {ID: "evt_1", Resource: payments.ResourcePayment, ResourceID: "pi_1"},
		`{"id":"evt_2","type":"refund.updated","data":{"object":{"id":"re_1"}}}`:                          {ID: "evt_2", Resource: payments.ResourceRefund, ResourceID: "re_1"},
		`{"id":"evt_3","type":"charge.refunded","data":{"object":{"id":"ch_1","payment_intent":"pi_1"}}}`: {ID: "evt_3", Resource: payments.ResourcePayment, ResourceID: "pi_1"},
	} {
		if e, err := g.ParseWebhook([]byte(body), sign(body)); err != nil || e != want {
			t.Errorf("e = %+v, err = %v, want %+v", e, err, want)
		}
	}
	other := `{"id":"evt_4","type":"account.updated","data":{"object":{"id":"acct_1"}}}`
	if _, err := g.ParseWebhook([]byte(other), sign(other)); !errors.Is(err, payments.ErrIgnoredEvent) {
		t.Errorf("err = %v", err)
	}
	if _, err := g.ParseWebhook([]byte(other), http.Header{}); !errors.Is(err, payments.ErrInvalidSignature) {
		t.Errorf("err = %v", err)
	}
}
