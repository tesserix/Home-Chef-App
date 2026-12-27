package services

import (
	"strings"
	"testing"

	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestStripeReceipt(t *testing.T) {
	o := &models.Order{PaymentProvider: models.PaymentProviderStripe, StripeDirectAccount: "merchant:acct_fixture", StripePaymentIntentID: "pi_fixture", Currency: "AUD", ModePartition: models.ModePartition{Mode: models.ChefModeLive}, Total: 12.50, PaymentStatus: models.PaymentCompleted}
	body := `{"id":"pi_fixture","livemode":true,"status":"succeeded","amount":1250,"amount_received":1250,"currency":"aud","latest_charge":{"id":"ch_fixture","payment_intent":"pi_fixture","balance_transaction":{"source":"ch_fixture","currency":"aud","amount":1250,"fee":51,"net":1199}}}`
	for _, currency := range []string{"AUD", "NZD"} {
		o.Currency = currency
		raw := strings.ReplaceAll(body, "aud", strings.ToLower(currency))
		result := parseStripeReceipt(o, []byte(raw))
		require.Equal(t, "confirmed", result.Status)
		require.Equal(t, 12.50, result.Gross)
		require.Equal(t, 0.51, *result.Fee)
		require.Equal(t, 11.99, *result.Net)
		for _, pair := range [][2]string{{"1199", "1200"}, {"true", "false"}, {"pi_fixture", "pi_other"}, {"\"source\":\"ch_fixture\"", "\"source\":\"ch_other\""}, {"\"fee\":51,", ""}, {"1250", "1200"}, {strings.ToLower(currency), "usd"}} {
			bad := parseStripeReceipt(o, []byte(strings.Replace(raw, pair[0], pair[1], 1)))
			require.Equal(t, "unavailable", bad.Status)
			require.Nil(t, bad.Net)
			require.Nil(t, bad.Fee)
		}
		pending := parseStripeReceipt(o, []byte(strings.Split(raw, `"balance_transaction":`)[0]+`"balance_transaction":null}}`))
		require.Equal(t, "pending", pending.Status)
		require.Nil(t, pending.Net)
	}
	o.StripeDirectAccount = ""
	require.False(t, HasDirectReceipt(o))
}
