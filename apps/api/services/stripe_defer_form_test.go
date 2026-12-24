package services

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaymentIntentForm_DeferTransferKeepsSettlementMerchant(t *testing.T) {
	form := paymentIntentForm(&StripePaymentIntentRequest{Amount: 5000, Currency: "aud", DestinationAccount: "acct_1", ApplicationFeeCents: 400, DeferTransfer: true})

	require.Equal(t, "acct_1", form.Get("on_behalf_of"))
	require.Empty(t, form.Get("transfer_data[destination]"))
	require.Empty(t, form.Get("application_fee_amount"))
}
