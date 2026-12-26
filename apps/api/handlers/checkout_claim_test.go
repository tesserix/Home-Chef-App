package handlers

import (
	"testing"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestCheckoutClaimIsAtomicAndBoundToBuyerAndCart(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.ProcessedEvent{}))
	buyer, key := uuid.New(), uuid.New()
	request := CreateOrderRequest{CheckoutID: &key, ChefID: uuid.New(), Tip: 2}
	claim, err := checkoutClaim(buyer, request)
	require.NoError(t, err)
	tx := db.Begin()
	order := uuid.New()
	won, err := claim.reserve(tx, order)
	require.NoError(t, err)
	require.True(t, won)
	require.NoError(t, tx.Rollback().Error)
	won, err = claim.reserve(db, order)
	require.NoError(t, err)
	require.True(t, won)
	won, err = claim.reserve(db, uuid.New())
	require.NoError(t, err)
	require.False(t, won)
	got, err := claim.lookup(db)
	require.NoError(t, err)
	require.Equal(t, order, got)
	request.Tip++
	changed, err := checkoutClaim(buyer, request)
	require.NoError(t, err)
	_, err = changed.lookup(db)
	require.ErrorIs(t, err, errCheckoutChanged)
	other, err := checkoutClaim(uuid.New(), request)
	require.NoError(t, err)
	got, err = other.lookup(db)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, got)
}
