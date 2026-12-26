package handlers

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

// CollectOnReader is owner-only. The customer must have selected the reader
// when placing this pickup order, before any online intent could be issued.
func (h *PaymentHandler) CollectOnReader(c *gin.Context) {
	actor, ok := middleware.GetUserID(c)
	kitchen, _ := middleware.KitchenUserID(c)
	var req struct {
		CheckOnly bool   `json:"checkOnly"`
		Number    string `json:"orderNumber" binding:"required,max=80"`
	}
	if !ok || actor != kitchen || c.ShouldBindJSON(&req) != nil {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	var order models.Order
	db := database.DB.WithContext(c.Request.Context())
	if err := db.Preload("Chef").Preload("Customer").
		Where("order_number = ? AND payment_method IN ? AND chef_id IN (?)", strings.TrimSpace(req.Number), []string{services.StripeReaderMethod, "card_present"},
			db.Model(&models.ChefProfile{}).Select("id").Where("user_id = ?", actor)).First(&order).Error; err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if order.PaymentStatus == models.PaymentCompleted {
		c.JSON(http.StatusOK, gin.H{"status": "completed"})
		return
	}
	if order.StripeDirectAccount != "" || order.PaymentMethod != services.StripeReaderMethod || order.PaymentProvider != models.PaymentProviderStripe || order.Status != models.OrderStatusPending ||
		order.PaymentStatus != models.PaymentPending || order.FulfillmentType != models.FulfillmentPickup ||
		order.Currency != "AUD" || order.Mode != models.NormalizeMode(order.Chef.Mode) || order.GatewayOrderID != "" ||
		order.WalletApplied != 0 || order.LoyaltyApplied != 0 || services.StripeReaderFor(db, &order.Chef) == "" {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	if req.CheckOnly {
		client := h.stripePayments(&order)
		if client == nil || order.StripePaymentIntentID == "" || client.IsTestMode() != (order.Mode == models.ChefModeTest) {
			c.AbortWithStatus(http.StatusConflict)
			return
		}
		pi, err := client.FetchPaymentIntent(c.Request.Context(), order.StripePaymentIntentID)
		if err != nil || pi == nil || pi.ID != order.StripePaymentIntentID || pi.Livemode == client.IsTestMode() {
			c.AbortWithStatus(http.StatusBadGateway)
			return
		}
		processReader(c, client, &order, pi, true)
		return
	}
	h.createStripePayment(c, &order, order.CustomerID)
}

func processReader(c *gin.Context, st stripePayments, order *models.Order, pi *services.StripePaymentIntent, checkOnly bool) {
	client, ok := st.(interface {
		SendToReader(context.Context, string, string) error
	})
	if !ok || !slices.Contains(pi.PaymentMethodTypes, "card_present") || pi.OnBehalfOf != order.Chef.StripeAccountID {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	if pi.Status == "succeeded" {
		done, err := services.CompleteStripeOrder(c.Request.Context(), database.DB, order, pi)
		if err != nil || !done {
			c.AbortWithStatus(http.StatusConflict)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "completed"})
		return
	}
	if !checkOnly && pi.Status == "requires_payment_method" {
		reader := services.StripeReaderFor(database.DB, &order.Chef)
		if err := client.SendToReader(c.Request.Context(), reader, pi.ID); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Check the reader and order before retrying"})
			return
		}
	}
	c.JSON(http.StatusAccepted, gin.H{"status": "pending", "amount": pi.Amount, "currency": "AUD"})
}

// ReaderAvailable only advertises the action to the paired kitchen owner.
func (h *PaymentHandler) ReaderAvailable(c *gin.Context) {
	actor, ok := middleware.GetUserID(c)
	kitchen, _ := middleware.KitchenUserID(c)
	var chef models.ChefProfile
	db := database.DB.WithContext(c.Request.Context())
	available := ok && actor == kitchen && db.Where("user_id = ?", actor).First(&chef).Error == nil && services.StripeReaderFor(db, &chef) != ""
	c.JSON(http.StatusOK, gin.H{"available": available})
}
