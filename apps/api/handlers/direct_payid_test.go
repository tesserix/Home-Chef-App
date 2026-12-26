package handlers

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

func TestDirectPayIDMatchesBookedCreditOnce(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.PayIDRequest{}, &models.PayIDCredit{}))
	customer := payUser(t, db, "customer")
	other := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	now := time.Now().UTC().Truncate(time.Second)
	orderID := payOrderOn(t, db, "payid", customer, chef, "pending", 35, "", "")
	require.NoError(t, db.Exec("UPDATE orders SET currency='AUD', mode='test' WHERE id=?", orderID).Error)
	var order models.Order
	require.NoError(t, db.First(&order, "id=?", orderID).Error)
	request := services.NewPayIDRequest(order, "test@example.invalid", "Fe3dr Test", now)
	require.NoError(t, db.Create(&request).Error)
	register := func(r *gin.Engine, h *PaymentHandler) { r.GET("/payments/order/:orderId/payid", h.PayIDInstructions) }
	url := "/payments/order/" + orderID.String() + "/payid"
	require.Equal(t, 404, callPay(other, http.MethodGet, url, register, nil).Code)
	for range 2 {
		resp := callPay(customer, http.MethodGet, url, register, nil)
		require.Equal(t, 200, resp.Code, resp.Body.String())
		require.Contains(t, resp.Body.String(), request.Reference)
		require.Contains(t, resp.Body.String(), "test@example.invalid")
	}
	actor := uuid.New()
	credit := models.PayIDCredit{TransactionID: "bank-1", Reference: request.Reference, AmountMinor: 3500, Currency: "AUD", Mode: "test", ReceivedAt: now.Add(time.Minute), VerifiedBy: actor}
	for i, mutate := range []func(*models.PayIDCredit){
		func(c *models.PayIDCredit) { c.AmountMinor-- },
		func(c *models.PayIDCredit) { c.AmountMinor++ },
		func(c *models.PayIDCredit) { c.Reference = "" },
		func(c *models.PayIDCredit) { c.Currency = "NZD" },
		func(c *models.PayIDCredit) { c.Mode = "live" },
		func(c *models.PayIDCredit) { c.ReceivedAt = now.Add(time.Hour) },
	} {
		bad := credit
		bad.TransactionID = uuid.NewString()
		mutate(&bad)
		result, err := services.RecordPayIDCredit(db, bad, now.Add(2*time.Hour))
		require.NoError(t, err)
		require.Equal(t, "review", result.Status, i)
	}
	require.Equal(t, "pending", paymentStatusOf(t, db, orderID))
	require.Zero(t, countOutbox(t, db, services.SubjectChefNewOrder))
	for range 2 {
		result, err := services.RecordPayIDCredit(db, credit, now.Add(2*time.Minute))
		require.NoError(t, err)
		require.Equal(t, "matched", result.Status)
	}
	require.Equal(t, "completed", paymentStatusOf(t, db, orderID))
	require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
	require.EqualValues(t, 1, countOutbox(t, db, services.SubjectChefNewOrder))
	credit.AmountMinor++
	_, err := services.RecordPayIDCredit(db, credit, now.Add(2*time.Minute))
	require.ErrorIs(t, err, services.ErrPayIDConflict)
	credit.AmountMinor--
	credit.TransactionID = "bank-2"
	result, err := services.RecordPayIDCredit(db, credit, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.Equal(t, "review", result.Status)
	require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
}
