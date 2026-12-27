package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

// ResumePayTo returns an existing checkout to the signed-in buyer. A scan
// cannot create an order, switch provider or replace a submitted intent.
func (h *PaymentHandler) ResumePayTo(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	buyer, ok := middleware.GetUserID(c)
	id, err := uuid.Parse(c.Param("orderId"))
	if !ok || err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	var order models.Order
	if err := db.Preload("Chef").Where("id = ? AND customer_id = ?", id, buyer).First(&order).Error; err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	useVerifiedTestDestination(db, &order)
	conflict := func() {
		c.JSON(http.StatusConflict, gin.H{"error": "Checkout unavailable. Check your order for payment updates."})
	}
	if order.Status != models.OrderStatusPending || order.PaymentStatus != models.PaymentPending ||
		order.PaymentProvider != models.PaymentProviderStripe || order.GatewayOrderID != "" ||
		order.StripePaymentIntentID == "" || !strings.EqualFold(order.Currency, "AUD") ||
		order.Chef.StripeAccountID == "" || order.WalletApplied != 0 || order.LoyaltyApplied != 0 {
		conflict()
		return
	}
	st := h.stripePayments(&order)
	if st == nil || st.IsTestMode() != (order.Mode == models.ChefModeTest) || st.GetPublishableKey() == "" {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	pi, err := st.FetchPaymentIntent(c.Request.Context(), order.StripePaymentIntentID)
	if err != nil || pi == nil {
		c.AbortWithStatus(http.StatusBadGateway)
		return
	}
	if !pi.OffersPayTo() || pi.ID != order.StripePaymentIntentID || pi.Status != "requires_payment_method" ||
		pi.Livemode == st.IsTestMode() || (order.StripeDirectAccount == "" && pi.OnBehalfOf != order.Chef.StripeAccountID) || (order.StripeDirectAccount != "" && (pi.OnBehalfOf != "" || order.StripeDirectAccount != order.Chef.StripeAccountID)) ||
		pi.Amount <= 0 || pi.Amount != services.ToMinor(order.Total, "AUD") || pi.ClientSecret == "" {
		conflict()
		return
	}
	var count int64
	if err := db.Model(&models.Order{}).Where("id = ? AND customer_id = ? AND status = ? AND payment_status = ? AND stripe_payment_intent_id = ? AND total = ?",
		id, buyer, order.Status, order.PaymentStatus, pi.ID, order.Total).Count(&count).Error; err != nil || count != 1 {
		conflict()
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"stripePaymentIntentId": pi.ID, "clientSecret": pi.ClientSecret,
		"standalone": services.IsKitchenRoute(order.StripeDirectAccount),
		"stripeAccountId": services.StripeSDKAccount(&order), "merchantName": order.Chef.BusinessName,
		"publishableKey": st.GetPublishableKey(), "amount": pi.Amount, "currency": "AUD",
	})
}
