package handlers

import (
	"testing"

	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

func TestSandboxReceipt(t *testing.T) {
	ok := services.StripePaymentIntent{ID: "pi_test", Amount: 1250, AmountReceived: 1250, Currency: "aud", OnBehalfOf: "acct_test", Status: "succeeded"}
	require.True(t, sandboxPaid(&ok, "acct_test", "AUD", 1250))
	require.False(t, sandboxPaid(&ok, "acct_other", "AUD", 1250))
	require.False(t, sandboxPaid(&ok, "acct_test", "NZD", 1250))
	require.False(t, sandboxPaid(&ok, "acct_test", "AUD", 100))
	ok.Livemode = true
	require.False(t, sandboxPaid(&ok, "acct_test", "AUD", 1250))
	ok.Livemode = false
	ok.Status = "processing"
	require.False(t, sandboxPaid(&ok, "acct_test", "AUD", 1250))
}
