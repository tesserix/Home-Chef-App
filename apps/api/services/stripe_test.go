package services

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type stripeTransport func(*http.Request) (*http.Response, error)

func (f stripeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStripeIntentCreateUsesIdempotencyAndRequestContext(t *testing.T) {
	type contextKey struct{}
	ctx := context.WithValue(t.Context(), contextKey{}, "request")
	client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "request", r.Context().Value(contextKey{}))
		require.Equal(t, "order-123", r.Header.Get("Idempotency-Key"))
		require.Equal(t, "/v1/payment_intents", r.URL.Path)
		require.NoError(t, r.ParseForm())
		require.Equal(t, "aud", r.Form.Get("currency"))
		require.Equal(t, "5000", r.Form.Get("amount"))
		require.Equal(t, "acct_vendor", r.Form.Get("transfer_data[destination]"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"pi_test","amount":5000,"currency":"aud","status":"requires_payment_method","client_secret":"fixture"}`)), Header: http.Header{}}, nil
	})}}
	intent, err := client.CreatePaymentIntent(ctx, &StripePaymentIntentRequest{Amount: 5000, Currency: "AUD", DestinationAccount: "acct_vendor", IdempotencyKey: "order-123"})
	require.NoError(t, err)
	require.Equal(t, "pi_test", intent.ID)
}

func TestStripeErrorsDoNotExposeProviderResponseBody(t *testing.T) {
	client := &StripeClient{httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"private payment details","client_secret":"do_not_log"}}`)), Header: http.Header{}}, nil
	})}}
	_, err := client.FetchPaymentIntent(t.Context(), "pi_test")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private payment details")
	require.NotContains(t, err.Error(), "do_not_log")
	require.Contains(t, err.Error(), "400")
}

func TestStripeKeyIDNeverReturnsSecretMaterial(t *testing.T) {
	client := &StripeClient{secretKey: "sk_test_do_not_expose"}
	require.Empty(t, client.GetSecretKeyID())
}

func TestStripeRefundRejectsMissingIdempotencyBeforeSending(t *testing.T) {
	calls := 0
	client := &StripeClient{httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"re_test","status":"succeeded"}`)), Header: http.Header{}}, nil
	})}}
	_, err := client.CreateRefund(&StripeRefundRequest{PaymentIntent: "pi_test", Amount: 500})
	require.Error(t, err)
	require.Zero(t, calls)
}

func TestStripeRefundSendsStableKeyAndReversesBothShares(t *testing.T) {
	for _, currency := range []string{"aud", "nzd"} {
		t.Run(currency, func(t *testing.T) {
			calls := 0
			client := &StripeClient{httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "test-refund", r.Header.Get("Idempotency-Key"))
				require.Equal(t, "/v1/refunds", r.URL.Path)
				require.NoError(t, r.ParseForm())
				require.Equal(t, "500", r.Form.Get("amount"))
				require.Equal(t, "pi_test", r.Form.Get("payment_intent"))
				require.Equal(t, "true", r.Form.Get("reverse_transfer"))
				require.Equal(t, "true", r.Form.Get("refund_application_fee"))
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"re_test","status":"succeeded","amount":500,"currency":"` + currency + `"}`)), Header: http.Header{}}, nil
			})}}
			req := &StripeRefundRequest{PaymentIntent: "pi_test", Amount: 500, IdempotencyKey: "test-refund", ReverseTransfer: true, RefundApplicationFee: true}
			for i := 0; i < 2; i++ {
				result, err := client.CreateRefund(req)
				require.NoError(t, err)
				require.Equal(t, 500, result.Amount)
				require.Equal(t, currency, result.Currency)
			}
			require.Equal(t, 2, calls)
		})
	}
}

func TestStripeDestinationChargeUsesVendorAsSettlementMerchant(t *testing.T) {
	for _, destination := range []string{"acct_nz_vendor", "acct_au_vendor", ""} {
		t.Run(destination, func(t *testing.T) {
			client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
				require.NoError(t, r.ParseForm())
				require.Equal(t, destination, r.Form.Get("transfer_data[destination]"))
				require.Equal(t, destination, r.Form.Get("on_behalf_of"))
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"pi_test","status":"requires_payment_method"}`)), Header: http.Header{}}, nil
			})}}
			_, err := client.CreatePaymentIntent(t.Context(), &StripePaymentIntentRequest{Amount: 2062, Currency: "NZD", DestinationAccount: destination, IdempotencyKey: "order-test"})
			require.NoError(t, err)
		})
	}
}

func TestStripeCancellationUsesSameIntentAndStableIdempotency(t *testing.T) {
	client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/payment_intents/pi_saved/cancel", r.URL.Path)
		require.Equal(t, "fe3dr-settlement-cancel-pi_saved", r.Header.Get("Idempotency-Key"))
		require.NoError(t, r.ParseForm())
		require.Equal(t, "abandoned", r.Form.Get("cancellation_reason"))
		require.Len(t, r.Form, 1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"pi_saved","on_behalf_of":"acct_nz_vendor","status":"canceled"}`)), Header: http.Header{}}, nil
	})}}
	for i := 0; i < 2; i++ {
		pi, err := client.CancelPaymentIntent(t.Context(), "pi_saved")
		require.NoError(t, err)
		require.Equal(t, "pi_saved", pi.ID)
		require.Equal(t, "acct_nz_vendor", pi.OnBehalfOf)
	}
}

func TestStripeDriverTransferRequiresStableIdempotency(t *testing.T) {
	calls := 0
	client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "driver-delivery-123", r.Header.Get("Idempotency-Key"))
		require.NoError(t, r.ParseForm())
		require.Equal(t, "acct_driver", r.Form.Get("destination"))
		require.Equal(t, "nzd", r.Form.Get("currency"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"tr_test","amount":1000,"currency":"nzd","destination":"acct_driver"}`)), Header: http.Header{}}, nil
	})}}
	req := &StripeTransferRequest{Amount: 1000, Currency: "NZD", Destination: "acct_driver"}
	_, err := client.CreateTransfer(req)
	require.Error(t, err)
	require.Zero(t, calls)
	req.IdempotencyKey = "driver-delivery-123"
	for i := 0; i < 2; i++ {
		result, err := client.CreateTransfer(req)
		require.NoError(t, err)
		require.Equal(t, "tr_test", result.ID)
	}
	require.Equal(t, 2, calls)
}

func TestFetchStripePayToMethod(t *testing.T) {
	client := &StripeClient{httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "payment_method", r.URL.Query().Get("expand[]"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"pi_saved","payment_method":{"type":"payto"},"payment_method_types":["card","payto"],"currency":"aud"}`)), Header: http.Header{}}, nil
	})}}
	intent, err := client.FetchPaymentIntent(t.Context(), "pi_saved")
	require.NoError(t, err)
	require.True(t, intent.OffersPayTo())
	require.Equal(t, "payto", intent.Method)
	intent.Currency = "nzd"
	require.False(t, intent.OffersPayTo())
}

func TestStripeConnectPayToOnlyForAustralianChefs(t *testing.T) {
	for _, tc := range []struct {
		country string
		chef    bool
		want    string
	}{{"AU", true, "true"}, {"AU", false, ""}, {"NZ", true, ""}} {
		client := &StripeClient{httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
			require.NoError(t, r.ParseForm())
			require.Equal(t, tc.want, r.Form.Get("capabilities[payto_payments][requested]"))
			require.Equal(t, "true", r.Form.Get("capabilities[card_payments][requested]"))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"acct_test"}`)), Header: http.Header{}}, nil
		})}}
		_, err := client.CreateConnectAccount(&StripeConnectAccountRequest{Country: tc.country, RequestPayTo: tc.chef, IdempotencyKey: "account-test"})
		require.NoError(t, err)
	}
}

func TestStripeWalletMethodFromExpandedPayment(t *testing.T) {
	client := &StripeClient{httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"pi_saved","payment_method":{"type":"card","card":{"wallet":{"type":"apple_pay"}}}}`)), Header: http.Header{}}, nil
	})}}
	pi, err := client.FetchPaymentIntent(t.Context(), "pi_saved")
	require.NoError(t, err)
	require.Equal(t, "apple_pay", pi.Method)
}

func TestStripeTerminalKeepsConnectSplitAndBindsReader(t *testing.T) {
	form := paymentIntentForm(&StripePaymentIntentRequest{CardPresent: true, Currency: "AUD", Amount: 3500, DestinationAccount: "acct_chef", ApplicationFeeCents: 350})
	require.Equal(t, "card_present", form.Get("payment_method_types[]"))
	require.Empty(t, form.Get("automatic_payment_methods[enabled]"))
	require.Equal(t, "acct_chef", form.Get("transfer_data[destination]"))
	require.Equal(t, "350", form.Get("application_fee_amount"))
	client := &StripeClient{secretKey: "sk_test_fixture", httpClient: &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "/v1/terminal/readers/tmr_fixture/process_payment_intent", r.URL.Path)
		require.NoError(t, r.ParseForm())
		intent := r.Form.Get("payment_intent")
		require.Contains(t, []string{"pi_fixture", "pi_wrong"}, intent)
		require.Equal(t, "reader-tmr_fixture-"+intent, r.Header.Get("Idempotency-Key"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"tmr_fixture","action":{"status":"in_progress","process_payment_intent":{"payment_intent":"pi_fixture"}}}`)), Header: http.Header{}}, nil
	})}}
	require.NoError(t, client.SendToReader(t.Context(), "tmr_fixture", "pi_fixture"))
	require.Error(t, client.SendToReader(t.Context(), "tmr_fixture", "pi_wrong"))
}
