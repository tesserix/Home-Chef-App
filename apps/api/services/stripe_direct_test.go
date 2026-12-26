package services

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

type directTransport func(*http.Request) (*http.Response, error)

func (f directTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDirectStripeIsolation(t *testing.T) {
	t.Setenv("STRIPE_AU_TEST_DIRECT_CHARGES", "true")
	t.Setenv("STRIPE_NZ_LIVE_DIRECT_CHARGES", "true")
	require.True(t, DirectStripeEnabled("AU", models.ChefModeTest))
	require.True(t, DirectStripeEnabled("NZ", models.ChefModeLive))
	require.False(t, DirectStripeEnabled("AU", models.ChefModeLive))
	require.False(t, DirectStripeEnabled("IN", models.ChefModeTest))
	require.False(t, DirectStripeEnabled("AU", "unknown"))

	expect := "acct_vendor"
	base := &StripeClient{secretKey:"sk_test_fixture", httpClient:&http.Client{Transport:directTransport(func(r *http.Request) (*http.Response,error) {
		require.Equal(t, expect, r.Header.Get("Stripe-Account"))
		require.NoError(t, r.ParseForm())
		for _, field := range []string{"transfer_data[destination]", "on_behalf_of", "application_fee_amount", "reverse_transfer", "refund_application_fee"} {
			require.False(t, r.Form.Has(field), field)
		}
		return &http.Response{StatusCode:200, Body:io.NopCloser(strings.NewReader(`{"id":"pi_fixture"}`))},nil
	})}}
	order := &models.Order{Currency:"AUD", StripeDirectAccount:expect}
	scoped := base.ForOrder(order)
	require.NotNil(t, scoped)
	_,err := scoped.CreatePaymentIntent(context.Background(), &StripePaymentIntentRequest{Amount:1000,Currency:"aud",IdempotencyKey:"one"})
	require.NoError(t, err)
	_,err = scoped.FetchPaymentIntent(context.Background(),"pi_fixture")
	require.NoError(t,err)
	_,err = scoped.CreateRefund(&StripeRefundRequest{IdempotencyKey:"refund",PaymentIntent:"pi_fixture",Amount:200,ReverseTransfer:true,RefundApplicationFee:true})
	require.NoError(t,err)
	order.Currency="INR"
	require.Nil(t,base.ForOrder(order))
	order.Currency="NZD"
	order.StripeDirectAccount="bad"
	require.Nil(t,base.ForOrder(order))
	expect=""
	_,err=base.FetchPaymentIntent(context.Background(),"pi_legacy")
	require.NoError(t,err)
}

func TestMerchantRefundTotals(t *testing.T) {
	order := &models.Order{StripePaymentIntentID: "pi_1", Currency: "NZD", Total: 10, StripeDirectAccount: "acct_nz", Mode: models.ChefModeTest}
	response := `{"data":[{"id":"re_2","payment_intent":"pi_1","currency":"nzd","status":"pending","amount":700},{"id":"re_1","payment_intent":"pi_1","currency":"nzd","status":"succeeded","amount":300}]}`
	client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: directTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "acct_nz", r.Header.Get("Stripe-Account"))
		require.Equal(t, "pi_1", r.URL.Query().Get("payment_intent"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}}
	for range 2 {
		total, id, err := client.ForOrder(order).MerchantRefundTotal(context.Background(), order)
		require.NoError(t, err)
		require.Equal(t, 300, total)
		require.Equal(t, "re_1", id)
	}
	response = strings.ReplaceAll(response, "pi_1", "pi_wrong")
	_, _, err := client.ForOrder(order).MerchantRefundTotal(context.Background(), order)
	require.Error(t, err)
}
