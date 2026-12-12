package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type driverTransferStub struct {
	calls    int
	fail     bool
	requests []*StripeTransferRequest
}

func (s *driverTransferStub) CreateTransfer(req *StripeTransferRequest) (*StripeTransfer, error) {
	s.calls++
	s.requests = append(s.requests, req)
	if s.fail {
		return nil, errors.New("provider unavailable")
	}
	return &StripeTransfer{ID: "tr_fixture", Amount: req.Amount, Currency: req.Currency, Destination: req.Destination}, nil
}
func TestDriverStripePayoutPersistsRetriesAndDoesNotPayTwice(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.DriverStripePayout{}))
	id := uuid.New()
	row := models.DriverStripePayout{DeliveryID: id, OrderID: uuid.New(), Amount: 1234, Currency: "nzd", Destination: "acct_original", Mode: "test", Status: "pending"}
	require.NoError(t, db.Create(&row).Error)
	gateway := &driverTransferStub{fail: true}
	now := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	require.Error(t, processDriverStripePayout(context.Background(), db, id, gateway, now))
	var saved models.DriverStripePayout
	require.NoError(t, db.First(&saved, "delivery_id=?", id).Error)
	require.Equal(t, "pending", saved.Status)
	require.Equal(t, 1, saved.Attempts)
	gateway.fail = false
	require.NoError(t, processDriverStripePayout(context.Background(), db, id, gateway, now.Add(5*time.Minute)))
	require.NoError(t, processDriverStripePayout(context.Background(), db, id, gateway, now.Add(10*time.Minute)))
	require.Equal(t, 2, gateway.calls)
	require.Equal(t, gateway.requests[0].IdempotencyKey, gateway.requests[1].IdempotencyKey)
	require.Equal(t, "acct_original", gateway.requests[1].Destination)
	require.Equal(t, 1234, gateway.requests[1].Amount)
	require.NoError(t, db.First(&saved, "delivery_id=?", id).Error)
	require.Equal(t, "paid", saved.Status)
	require.Equal(t, "tr_fixture", saved.TransferID)
}
func TestDriverStripePayoutStopsUncertainRetriesAfterIdempotencyWindow(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.DriverStripePayout{}))
	now := time.Now().UTC()
	old := now.Add(-24 * time.Hour)
	row := models.DriverStripePayout{DeliveryID: uuid.New(), OrderID: uuid.New(), Amount: 100, Currency: "aud", Destination: "acct_driver", Status: "pending", FirstAttemptAt: &old}
	require.NoError(t, db.Create(&row).Error)
	gateway := &driverTransferStub{}
	require.NoError(t, processDriverStripePayout(context.Background(), db, row.DeliveryID, gateway, now))
	require.Zero(t, gateway.calls)
	require.NoError(t, db.First(&row, "delivery_id=?", row.DeliveryID).Error)
	require.Equal(t, "review_required", row.Status)
}
