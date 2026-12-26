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

func TestDriverStripePayoutQueueExcludesHistoricalTransfers(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.DriverStripePayout{}))
	for _, ddl := range []string{
		"CREATE TABLE platform_settings (id text PRIMARY KEY DEFAULT '00000000-0000-0000-0000-000000000001',key text UNIQUE,value text)",
		"CREATE TABLE orders (id text PRIMARY KEY,currency text,mode text,payment_provider text,payment_status text,stripe_direct_account text)",
		"CREATE TABLE delivery_partners (id text PRIMARY KEY,stripe_account_id text,payout_country text,stripe_payouts_enabled boolean)",
		"CREATE TABLE deliveries (id text PRIMARY KEY,order_id text,delivery_partner_id text,total_payout real,status text,delivered_at datetime)",
	} {
		require.NoError(t, db.Exec(ddl).Error)
	}
	_, ok := driverStripePayoutCutover(db)
	require.False(t, ok)
	cutover := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	require.NoError(t, db.Exec("INSERT INTO platform_settings (key,value) VALUES (?,?)", driverStripePayoutCutoverKey, cutover.Format(time.RFC3339Nano)).Error)
	saved, ok := driverStripePayoutCutover(db)
	require.True(t, ok)
	require.Equal(t, cutover, saved)
	driver := uuid.New()
	require.NoError(t, db.Exec("INSERT INTO delivery_partners VALUES (?,'acct_fixture','AU',true)", driver).Error)
	var currentID uuid.UUID
	for _, offset := range []time.Duration{-time.Second, time.Second} {
		order, delivery := uuid.New(), uuid.New()
		require.NoError(t, db.Exec("INSERT INTO orders VALUES (?,'AUD','live','stripe','completed','')", order).Error)
		require.NoError(t, db.Exec("INSERT INTO deliveries VALUES (?,?,?,12.34,'delivered',?)", delivery, order, driver, cutover.Add(offset)).Error)
		if offset > 0 {
			currentID = delivery
		}
	}
	require.Error(t, queueDriverStripePayouts(db, time.Time{}))
	require.NoError(t, queueDriverStripePayouts(db, cutover))
	require.NoError(t, queueDriverStripePayouts(db, cutover))
	var rows []models.DriverStripePayout
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, currentID, rows[0].DeliveryID)
	require.Equal(t, 1234, rows[0].Amount)
	require.NoError(t, db.Exec("UPDATE platform_settings SET value='invalid' WHERE key=?", driverStripePayoutCutoverKey).Error)
	_, ok = driverStripePayoutCutover(db)
	require.False(t, ok)
}
