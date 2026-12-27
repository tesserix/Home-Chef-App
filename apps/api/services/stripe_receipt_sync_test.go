package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStripeReceiptSync(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.StripeChargeReceipt{}))
	require.NoError(t, db.Exec(`CREATE TABLE orders (id TEXT PRIMARY KEY, chef_id TEXT, mode TEXT, currency TEXT,
		payment_provider TEXT, payment_status TEXT, stripe_direct_account TEXT, stripe_payment_intent_id TEXT,
		total REAL, created_at DATETIME, deleted_at DATETIME)`).Error)
	id, chef := uuid.New(), uuid.New()
	require.NoError(t, db.Exec(`INSERT INTO orders VALUES
		(?,?,'live','AUD','stripe','completed','merchant:acct_x','pi_x',12.50,NULL,NULL),
		(?,?,'test','NZD','stripe','pending','acct_y','pi_y',12.50,NULL,NULL),
		(?,?,'live','AUD','stripe','completed','','pi_z',12.50,NULL,NULL)`,
		id, chef, uuid.New(), chef, uuid.New(), chef).Error)
	now := time.Now().UTC()
	calls := 0
	var order models.Order
	fetch := func(_ context.Context, o *models.Order) *models.StripeReceipt {
		require.Equal(t, id, o.ID)
		order = *o
		calls++
		if calls == 1 {
			return &models.StripeReceipt{Status: "pending"}
		}
		fee, net := 0.51, 11.99
		return &models.StripeReceipt{Status: "confirmed", Gross: 12.50, Fee: &fee, Net: &net}
	}
	for _, h := range []int{0, 7, 8, 16} {
		require.NoError(t, syncStripeReceipts(context.Background(), db, now.Add(time.Duration(h)*time.Hour), fetch))
		if h < 8 {
			require.Equal(t, 1, calls)
			require.Nil(t, storedReceipt(db, &order))
		}
	}
	require.Equal(t, 2, calls)
	got := storedReceipt(db, &order)
	require.NotNil(t, got)
	require.Equal(t, 0.51, *got.Fee)
	require.Equal(t, 11.99, *got.Net)
	order.Mode = "test"
	require.Nil(t, storedReceipt(db, &order))
	order.Mode, order.ChefID = "live", uuid.New()
	require.Nil(t, storedReceipt(db, &order))
}
