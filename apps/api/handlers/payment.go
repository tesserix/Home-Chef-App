package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
)

// Currency resolution lives in services.CurrencyForCountry; services.ToMinor
// handles the currency-aware major→minor unit conversion (2 decimals for
// most, 0 for JPY/KRW/VND, 3 for KWD/BHD/OMR). Keeping those in one place
// prevents the "÷100 vs ÷1000 vs ÷1" bug from drifting across handlers.

type stripePayments interface {
	CreatePaymentIntent(context.Context, *services.StripePaymentIntentRequest) (*services.StripePaymentIntent, error)
	FetchPaymentIntent(context.Context, string) (*services.StripePaymentIntent, error)
	CancelPaymentIntent(context.Context, string) (*services.StripePaymentIntent, error)
	GetPublishableKey() string
	IsTestMode() bool
}

type PaymentHandler struct {
	stripe stripePayments
}

func (h *PaymentHandler) stripePayments(order *models.Order) stripePayments {
	if h.stripe != nil {
		return h.stripe
	}
	if client := services.StripeForOrder(order); client != nil {
		return client
	}
	return nil
}

func NewPaymentHandler() *PaymentHandler {
	return &PaymentHandler{}
}

// CreateOrderPayment prepares a payment through the order market's gateway.
//
// POST /payments/order/:orderId/create
func (h *PaymentHandler) CreateOrderPayment(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID, err := uuid.Parse(c.Param("orderId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	var order models.Order
	if err := database.DB.Preload("Chef").Preload("Customer").Preload("Delivery.DeliveryPartner").
		Where("id = ? AND customer_id = ?", orderID, userID).First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	if order.Status == models.OrderStatusCancelled || order.Status == models.OrderStatusRejected || order.Status == models.OrderStatusRefunded || order.PaymentStatus == models.PaymentRefunded {
		c.JSON(http.StatusConflict, gin.H{"error": "This order can no longer be paid"})
		return
	}
	if order.PaymentStatus == models.PaymentCompleted {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Order already paid"})
		return
	}

	// Wallet + loyalty credit to apply at checkout. The client sends INTENT — which
	// rails, and optionally how much of each — and the server recomputes the whole
	// allocation from live balances and the real order. Its answer is the only one
	// that counts.
	//
	// This is deliberate: the client used to compute a payable from its own cached
	// balance and post a rupee amount, so any drift between the two views showed the
	// customer one figure and charged another. An older build posting a bare
	// {"walletAmount": N} is read as an explicit wallet request.
	if order.PaymentMethod == services.StripeReaderMethod {
		c.JSON(http.StatusConflict, gin.H{"error": "Pay at the kitchen reader for this order"})
		return
	}
	rawBody, _ := io.ReadAll(c.Request.Body)
	var creditReq services.CreditRequest
	if len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &creditReq)
	}
	if !creditReq.UseWallet && creditReq.WalletAmount != nil && *creditReq.WalletAmount > 0 {
		creditReq.UseWallet = true
	}

	// A body-less call is a RETRY of an order whose credit was already chosen — the
	// "Pay now" button on an unpaid order, which has no checkout screen to ask
	// again. Reuse what is stamped on the order rather than reading the silence as
	// "no credit", which would quietly charge the customer the full total and drop
	// the credit they had already applied.
	if len(bytes.TrimSpace(rawBody)) <= 2 { // "" or "{}"
		if order.WalletApplied > 0 {
			amt := order.WalletApplied
			creditReq.UseWallet, creditReq.WalletAmount = true, &amt
		}
		if order.LoyaltyPointsSpent > 0 {
			pts := order.LoyaltyPointsSpent
			creditReq.UseLoyalty, creditReq.LoyaltyPoints = true, &pts
		}
	}

	// Freeze the platform commission rate on the order ONCE at checkout (#390),
	// for BOTH gateway paths. After this, order.CommissionRate is the single source
	// for the chef/driver split — a later admin retune of the runtime rate can no
	// longer make the settlement statement disagree with the transfer already sent.
	// Skip if already frozen (idempotent on a retry of an unpaid order).
	if order.StripeDirectAccount == "" && order.CommissionRate <= 0 && !strings.EqualFold(order.Currency, "AUD") {
		rate := services.GetCommissionRate(database.DB)
		database.DB.Model(&order).Update("commission_rate", rate)
		order.CommissionRate = rate // same request uses the frozen rate
	}

	provider, err := services.OrderCheckoutProvider(&order)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "payment_market_mismatch"})
		return
	}
	switch provider {
	case models.PaymentProviderStripe:
		if !services.KitchenLiveEnabled(database.DB, order.Chef.PayoutCountry, order.ChefID, order.StripeDirectAccount) && order.Mode != models.ChefModeTest && order.StripePaymentIntentID == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Live payments are not enabled for this market", "code": "market_not_enabled"})
			return
		}
		if creditReq.UseWallet || creditReq.UseLoyalty || order.WalletApplied > 0 || order.LoyaltyApplied > 0 {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Wallet and loyalty funding are not yet supported for Stripe payments", "code": "stripe_credit_unsupported"})
			return
		}
		h.createStripePayment(c, &order, userID)
	case models.PaymentProviderCashfree:
		h.createCashfreePayment(c, &order, userID, creditReq)
	default:
		log.Printf("checkout: no charge path for provider %q on order %s", provider, order.OrderNumber)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Payments aren't available for this kitchen right now"})
	}
}

// settleFullWalletOrder handles an order fully covered by credit: there is no
// gateway payment, so the chef/driver are paid entirely from the platform balance,
// the wallet and points are debited, and the order is marked paid (#141).
func (h *PaymentHandler) settleFullWalletOrder(c *gin.Context, order *models.Order, plan services.FundingPlan, walletApplied, loyaltyApplied, pointsSpent float64) {
	order.WalletApplied = walletApplied
	order.LoyaltyApplied = loyaltyApplied
	order.LoyaltyPointsSpent = pointsSpent
	if err := services.DebitOrderWallet(order); err != nil {
		log.Printf("full-wallet: debit failed order=%s: %v", order.OrderNumber, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not apply wallet credit"})
		return
	}
	if pointsSpent > 0 {
		if err := services.RedeemLoyaltyToOrder(database.DB, order.CustomerID, order.ID, pointsSpent); err != nil {
			log.Printf("full-wallet: loyalty debit failed order=%s: %v", order.OrderNumber, err)
			c.JSON(http.StatusBadRequest, gin.H{"error": "Could not apply loyalty points"})
			return
		}
	}

	// #555: guarded completion — emit order.paid + chef push ONLY on the single
	// pending→completed transition (a retried full-wallet settle no longer double-emits).
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		_, err := services.CompleteOrderPaymentTx(tx, order,
			map[string]interface{}{
				"payment_method":   "wallet",
				"payment_provider": "wallet",
				"wallet_applied":   walletApplied,
			},
			map[string]interface{}{
				"order_id":     order.ID.String(),
				"order_number": order.OrderNumber,
				"amount":       order.Total,
				"method":       "wallet",
				"provider":     "wallet",
			})
		return err
	}); err != nil {
		log.Printf("full-wallet: mark-paid failed order=%s: %v", order.OrderNumber, err)
	} else {
		// Referral reward (#38) on the referee's first paid order — idempotent.
		services.MaybeGrantReward(database.DB, order.ID)
		// Store credit covered the whole total — still a payment, and the only
		// confirmation the customer gets (#notify-money).
		services.NotifyPaymentSucceeded(database.DB, order.ID)
	}

	c.JSON(http.StatusOK, gin.H{
		"provider":      "wallet",
		"paid":          true,
		"amount":        0,
		"walletApplied": walletApplied,
		"orderNumber":   order.OrderNumber,
	})
}

// createStripePayment prepares or reuses a destination charge in the order's frozen currency.
func (h *PaymentHandler) createStripePayment(c *gin.Context, order *models.Order, userID uuid.UUID) {
	st := h.stripePayments(order)
	if st == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
		return
	}
	if (order.Mode == models.ChefModeTest) != st.IsTestMode() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe credentials do not match the order environment", "code": "stripe_mode_mismatch"})
		return
	}
	if (st.IsTestMode() && !strings.HasPrefix(st.GetPublishableKey(), "pk_test_")) ||
		(!st.IsTestMode() && !strings.HasPrefix(st.GetPublishableKey(), "pk_live_")) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe publishable key is not configured for this environment"})
		return
	}

	useVerifiedTestDestination(database.DB.WithContext(c.Request.Context()), order)
	if order.Chef.StripeAccountID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chef has not completed Stripe onboarding"})
		return
	}
	if !order.Chef.StripeChargesEnabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Chef's Stripe account is not ready to accept charges — onboarding may be incomplete"})
		return
	}

	// Order.Currency was stamped at creation from the chef's PayoutCountry.
	// Using that frozen value (instead of rederiving from chef) means a
	// mid-flight chef profile edit doesn't change the currency of an
	// already-placed order.
	currency := strings.ToLower(order.Currency)
	if currency == "" {
		currency = services.CurrencyForCountry(order.Chef.PayoutCountry)
	}
	totalMinor := services.ToMinor(order.Total, currency)

	// Chef receives NET: gross (subtotal + tax + chefTip, less any chef-funded
	// promo) minus commission and TDS (#390). Platform keeps the rest (commission +
	// TDS + deliveryFee + driverTip) as application_fee; the driver is paid out of
	// the platform balance via a follow-up Transfer on delivery confirmation.
	chefAmount := services.ChefNetPayoutFor(order)
	chefMinor := services.ToMinor(chefAmount, currency)
	applicationFee := totalMinor - chefMinor
	if applicationFee < 0 {
		applicationFee = 0
	}

	if order.StripePaymentIntentID == "" && !services.PaymentProviderActive(database.DB, services.StripeMarketForCurrency(currency), "stripe") {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Card payments are temporarily unavailable"})
		return
	}
	// Decided once, before the first charge attempt, so every retry sends the same request.
	direct := order.StripeDirectAccount != ""
	if !direct && order.StripePaymentIntentID == "" && order.Mode == models.ChefModeLive &&
		(services.KitchenBound(order.ChefID) || services.IsKitchenRoute(order.Chef.StripeAccountID)) {
		c.JSON(409, gin.H{"error": "Payment setup changed. Create a new reservation."})
		return
	}
	if direct {
		if order.StripeDirectAccount != order.Chef.StripeAccountID || order.Chef.PayoutCountry != services.StripeMarketForCurrency(currency) ||
			order.PlatformFee != 0 || order.CommissionRate != 0 || order.DriverTip != 0 ||
			(order.FulfillmentType != models.FulfillmentPickup && order.FulfillmentType != models.FulfillmentChefDelivery) {
			c.JSON(http.StatusConflict, gin.H{"error": "This order no longer matches the kitchen payment setup"})
			return
		}
		if order.StripePaymentIntentID == "" && !services.DirectMerchantReady(&order.Chef) {
			c.JSON(409, gin.H{"error": "This kitchen is not ready for direct Stripe payments"})
			return
		}
	}
	if !direct && config.AppConfig != nil && config.AppConfig.StripeWeeklyPayouts && order.StripePaymentIntentID == "" {
		if err := services.DeferChefTransfer(database.DB, order, order.Chef.StripeAccountID, currency); err != nil {
			log.Printf("Failed to record chef payout for order %s: %v", order.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to initiate payment"})
			return
		}
	}
	deferTransfer := !direct && services.IsChefTransferDeferred(database.DB, order.ID)
	destination := order.Chef.StripeAccountID
	if direct {
		destination, applicationFee = "", 0
	}

	createIntent := func(key string) (*services.StripePaymentIntent, error) {
		return st.CreatePaymentIntent(c.Request.Context(), &services.StripePaymentIntentRequest{
			CardPresent:         order.PaymentMethod == services.StripeReaderMethod,
			IdempotencyKey:      key,
			Amount:              totalMinor,
			Currency:            currency,
			ReceiptEmail:        order.Customer.Email,
			DestinationAccount:  destination,
			ApplicationFeeCents: applicationFee,
			DeferTransfer:       deferTransfer,
			Description:         fmt.Sprintf("Fe3dr order %s", order.OrderNumber),
			Metadata: map[string]string{
				"order_id":     order.ID.String(),
				"order_number": order.OrderNumber,
				"customer_id":  userID.String(),
				"chef_id":      order.ChefID.String(),
			},
		})
	}
	var pi *services.StripePaymentIntent
	var err error
	if order.StripePaymentIntentID != "" {
		pi, err = st.FetchPaymentIntent(c.Request.Context(), order.StripePaymentIntentID)
	} else {
		pi, err = createIntent("fe3dr-order-" + order.ID.String())
	}

	if err != nil {
		log.Printf("Failed to create Stripe PaymentIntent: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to initiate payment"})
		return
	}

	if pi == nil || pi.ID == "" || pi.Amount != totalMinor || !strings.EqualFold(pi.Currency, currency) || pi.Livemode == st.IsTestMode() ||
		(order.StripePaymentIntentID != "" && pi.ID != order.StripePaymentIntentID) {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Stripe payment does not match the order"})
		return
	}
	// Settlement merchant is immutable: retire an unpaid legacy intent before replacement.
	if !direct && order.StripePaymentIntentID != "" && (pi.Status == "requires_payment_method" || pi.Status == "requires_confirmation" || pi.Status == "canceled") {
		if pi.OnBehalfOf != "" && pi.OnBehalfOf != order.Chef.StripeAccountID {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Stripe settlement account does not match the order"})
			return
		}
		if pi.OnBehalfOf == "" {
			oldID := pi.ID
			if pi.Status != "canceled" {
				pi, err = st.CancelPaymentIntent(c.Request.Context(), oldID)
				if err != nil || pi == nil || pi.ID != oldID || pi.Status != "canceled" || pi.Amount != totalMinor || !strings.EqualFold(pi.Currency, currency) || pi.Livemode == st.IsTestMode() {
					c.JSON(http.StatusBadGateway, gin.H{"error": "Payment setup could not be refreshed; retry payment"})
					return
				}
			}
			pi, err = createIntent("fe3dr-order-" + order.ID.String() + "-settlement-" + oldID)
			if err != nil || pi == nil || pi.ID == "" || pi.ID == oldID || pi.OnBehalfOf != order.Chef.StripeAccountID || pi.Amount != totalMinor || !strings.EqualFold(pi.Currency, currency) || pi.Livemode == st.IsTestMode() {
				c.JSON(http.StatusBadGateway, gin.H{"error": "Payment setup could not be refreshed; retry payment"})
				return
			}
		}
	}
	if pi.Status == "canceled" {
		c.JSON(http.StatusConflict, gin.H{"error": "This payment was canceled; create a new order"})
		return
	}

	result := database.DB.WithContext(c.Request.Context()).Model(&models.Order{}).
		Where("status NOT IN ? AND payment_status IN ?", []models.OrderStatus{models.OrderStatusCancelled, models.OrderStatusRejected, models.OrderStatusRefunded}, []models.PaymentStatus{models.PaymentPending, models.PaymentFailed}).
		Where("id = ? AND (COALESCE(stripe_payment_intent_id, '') = ? OR stripe_payment_intent_id = ?)", order.ID, order.StripePaymentIntentID, pi.ID).Updates(map[string]interface{}{
		"stripe_payment_intent_id": pi.ID,
		"payment_provider":         "stripe",
	})
	if result.Error != nil {
		log.Printf("Stripe intent persistence failed for order %s: %v", order.ID, result.Error)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Payment could not be saved; retry payment creation"})
		return
	}

	if result.RowsAffected == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Payment changed; retry payment"})
		return
	}

	if order.PaymentMethod == services.StripeReaderMethod {
		processReader(c, st, order, pi, false)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"provider":              "stripe",
		"stripePaymentIntentId": pi.ID,
		"stripeAccountId":       services.StripeSDKAccount(order),
		"standalone":            services.IsKitchenRoute(order.StripeDirectAccount),
		"merchantName":          order.Chef.BusinessName,
		"submitted":             pi.Status == "processing" || pi.Status == "succeeded",
		"payToAvailable":        pi.OffersPayTo() && pi.Status == "requires_payment_method",
		"clientSecret":          pi.ClientSecret,
		"publishableKey":        st.GetPublishableKey(),
		"amount":                totalMinor,
		"currency":              strings.ToUpper(currency),
		"orderNumber":           order.OrderNumber,
		"prefill": gin.H{
			"name":  order.Customer.FirstName + " " + order.Customer.LastName,
			"email": order.Customer.Email,
			"phone": order.Customer.Phone,
		},
	})
}

// VerifyPayment verifies a payment after checkout on the client. The request
// body differs by provider — Stripe sends stripePaymentIntentId, Cashfree only
// an order id — so we look at the already-stamped order.payment_provider first
// to pick the code path.
// POST /payments/order/:orderId/verify
func (h *PaymentHandler) VerifyPayment(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	orderID, err := uuid.Parse(c.Param("orderId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	var req struct {
		// Stripe
		StripePaymentIntentID string `json:"stripePaymentIntentId"`
		// Cashfree. Only the order id — there is no client-side payment id or
		// signature to send, and none would be trusted: the Cashfree leg reads
		// the captured payment from the gateway itself.
		CashfreeOrderID string `json:"cashfreeOrderId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Scope by customer_id so a user cannot verify another user's order
	// (IDOR). Returning 404 (not 403) avoids leaking existence of other
	// orders.
	var order models.Order
	// Preload Chef + Delivery so wallet-funded orders can recompute the chef/driver
	// split and settle their platform-balance top-ups after capture (#141).
	if err := database.DB.Preload("Chef").Preload("Delivery.DeliveryPartner").
		Where("id = ? AND customer_id = ?", orderID, userID).First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	// IsKnownProvider, not NormalizeProvider: a row from the retired INR gateway
	// coerces to cashfree, and verifying it would hand Cashfree an order id it
	// never issued (#1132).
	if !models.IsKnownProvider(order.PaymentProvider) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This order was paid through a gateway that is no longer in service — contact support"})
		return
	}
	switch models.NormalizeProvider(order.PaymentProvider) {
	case models.PaymentProviderStripe:
		h.verifyStripePayment(c, &order, req.StripePaymentIntentID)
	case models.PaymentProviderCashfree:
		h.verifyCashfreePayment(c, &order, req.CashfreeOrderID)
	default:
		// Wallet: fully covered by store credit, so there is no capture to verify.
		c.JSON(http.StatusBadRequest, gin.H{"error": "This order was paid through a gateway that is no longer in service — contact support"})
	}
}

func (h *PaymentHandler) verifyStripePayment(c *gin.Context, order *models.Order, piID string) {
	if piID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "stripePaymentIntentId is required"})
		return
	}
	if order.StripePaymentIntentID != piID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "PaymentIntent ID mismatch"})
		return
	}

	st := h.stripePayments(order)
	if st == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
		return
	}

	pi, err := st.FetchPaymentIntent(c.Request.Context(), piID)
	if err != nil {
		log.Printf("Failed to fetch Stripe PaymentIntent %s: %v", piID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify payment"})
		return
	}

	if err := services.ValidateStripeOrderPayment(order, pi); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if order.PaymentStatus == models.PaymentRefunded {
		c.JSON(http.StatusConflict, gin.H{"error": "Order has been refunded"})
		return
	}
	completed, err := services.CompleteStripeOrder(c.Request.Context(), database.DB, order, pi)
	if err != nil {
		log.Printf("Stripe payment completion failed for order %s: %v", order.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Payment verification could not be saved; retry verification"})
		return
	}

	if !completed {
		c.JSON(http.StatusConflict, gin.H{"error": "Order is no longer payable"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Payment verified", "status": "completed"})
}

// InitiateRefund processes a refund for an order.
// Refunds go back to the customer at the gateway that captured them.
//
// Refund policies:
//   - Chef initiates refund via their dashboard (chef is responsible for refund decisions)
//   - Admin can force refund in dispute cases
//   - Before pickup: full refund
//   - After pickup/preparing: chef decides partial or full refund
//   - After delivery: no automatic refund (handled as dispute)
//
// refundWalletIdempotencyKey makes a refund-to-wallet credit idempotent per refund
// INSTANCE, not per order. It folds in how much was already refunded before this one
// (paise): a legitimate second partial goodwill refund — which #549 made repeatable by
// leaving the order non-terminal — gets a fresh key and actually credits, while a retry
// of the SAME refund (prior-refunded total unchanged) collides on the key and no-ops.
// Pre-#549 the per-order key was safe only because the first refund flipped the order
// terminal and blocked all repeats; now that repeats are legitimate, a per-order key
// would silently short the customer on the second refund while still clawing back the chef.
func refundWalletIdempotencyKey(prefix string, orderID uuid.UUID, priorRefunded float64) string {
	return fmt.Sprintf("%s:%s:%d", prefix, orderID, services.ToPaise(priorRefunded))
}

// claimRefundForProcessing atomically claims an order for refund processing by
// flipping completed→refunded in ONE conditional UPDATE. Returns won=true only for
// the caller that wins the flip; a concurrent duplicate (double-click / client retry)
// sees payment_status already flipped and gets won=false → the handler answers 409.
// This is the single serialization point shared by the to-wallet and gateway refund
// branches (#567 — the wallet branch previously had no such mutex, so two concurrent
// submits could lose-update refund_amount and double-claw the chef). The refund path
// reverts to completed after a PARTIAL refund so sequential partial goodwill refunds
// can re-claim (#549); a FULL refund keeps it refunded.
func claimRefundForProcessing(db *gorm.DB, orderID uuid.UUID) (bool, error) {
	res := db.Model(&models.Order{}).
		Where("id = ? AND payment_status = ?", orderID, models.PaymentCompleted).
		Update("payment_status", models.PaymentRefunded)
	return res.RowsAffected == 1, res.Error
}

// crossGuardRefundHold drives the payout hold to the state a refund implies. A
// FULL refund withholds/reverses the whole hold; a PARTIAL one leaves it
// releasable — the chef eats the refunded amount and keeps the remainder (#549),
// which the statement path already reflects, so there is nothing to move here.
func crossGuardRefundHold(orderID uuid.UUID, refundAmount float64, reason string, fullRefund, persistOK bool) error {
	if fullRefund {
		return services.WithholdOrReverseOrderHoldForRefund(database.DB, orderID, reason)
	}
	return nil
}

// POST /payments/order/:orderId/refund
func (h *PaymentHandler) InitiateRefund(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID, err := uuid.Parse(c.Param("orderId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	var req struct {
		Amount   float64 `json:"amount"` // 0 = full refund
		Reason   string  `json:"reason" binding:"required"`
		ToWallet bool    `json:"toWallet"` // credit store credit instead of reversing the gateway charge (#33)
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var order models.Order
	if err := database.DB.Preload("Chef").Where("id = ?", orderID).First(&order).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}

	// Determine who is initiating the refund
	initiatedBy := "system"
	// Check if the requester is the chef
	if order.Chef.UserID == userID {
		initiatedBy = "chef"
	} else {
		// Check if admin
		var user models.User
		if err := database.DB.First(&user, "id = ?", userID).Error; err == nil {
			if user.Role == models.RoleAdmin {
				initiatedBy = "admin"
			}
		}
	}

	if initiatedBy == "system" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Only the chef or admin can initiate refunds"})
		return
	}

	// #394: refuse orders that are refund-managed by a typed escrow flow. A
	// meal-plan-day or group order spawns a regular Order reachable here, but its
	// refund keyspace (mealplan-refund:<dayID> / grouporder-refund:<id>) is disjoint
	// from this endpoint's refund:<orderID> and bypasses Order.RefundAmount — a
	// generic refund would credit the customer a second time AND leave the chef's
	// held direct transfer unreversed. Route the caller to the correct flow.
	switch kind, kErr := services.TypedRefundOrderKind(database.DB, orderID); {
	case kErr != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check order type"})
		return
	case kind == services.TypedRefundMealPlanDay:
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "This order is part of a meal plan; refund it through the meal-plan refund flow, not the generic order refund"})
		return
	case kind == services.TypedRefundGroupOrder:
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "This is a group order; refund participants through the group-order cancellation flow, not the generic order refund"})
		return
	}

	if order.PaymentStatus != models.PaymentCompleted {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Can only refund completed payments"})
		return
	}

	// Best-effort pre-lock UX validation (friendly 400s for the common non-racing case).
	// The AUTHORITATIVE cap + claim + reserve happens under a row lock in
	// services.ReserveRefund below. Partial refunds via the chef-cancel path increment
	// order.RefundAmount but leave the order "completed", so RemainingRefundable subtracts
	// them — otherwise a chef could partial-refund there and then refund the whole total again.
	if req.Amount < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Refund amount cannot be negative"})
		return
	}
	// #560/#527: RemainingRefundable, NOT Total − RefundAmount — after a per-line cancel
	// the naive difference double-subtracts the refunded lines (Total was already reduced)
	// and would wrongly cap this refund at ~0, stranding the remaining live items' money.
	if pre := services.RemainingRefundable(&order); pre <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Order has already been fully refunded"})
		return
	} else if req.Amount > pre {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Refund amount cannot exceed the remaining refundable amount"})
		return
	}

	// #600: dedup a client retry-after-success. Once a PARTIAL refund fully succeeds RefundAmount
	// advances, so an app re-submitting the identical "refund ₹X" (its HTTP response was dropped)
	// computes a new gateway key + re-reserves → a second real refund. Claim the submission BEFORE
	// the reserve — keyed by the caller's Idempotency-Key header when present, else the
	// order+amount+reason within a short window. A duplicate returns idempotently without
	// refunding. Released on any pre-commit failure (via releaseReservation) so a legit retry
	// re-attempts; KEPT once the money moves so a retry dedups.
	clientKey := services.NormalizeRefundClientKey(c.GetHeader("Idempotency-Key"))
	proceed, dedupKey, dErr := services.ClaimRefundRequest(database.DB, order.ID, clientKey, int64(roundPaise(req.Amount)), req.Reason)
	if dErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process refund"})
		return
	}
	if !proceed {
		var cur models.Order
		_ = database.DB.Where("id = ?", order.ID).First(&cur).Error
		c.JSON(http.StatusOK, gin.H{
			"message": "Duplicate refund request ignored", "duplicate": true,
			"refundAmount": cur.RefundAmount,
		})
		return
	}

	// #611: reserve the refund UNDER A ROW LOCK — the same discipline the partial path
	// (RefundIssueToWallet) uses. ReserveRefund reads remaining + claims payment_status
	// (completed→refunded, the concurrency mutex) + increments refund_amount atomically in
	// ONE transaction, so a concurrent partial committing between the read and the claim can
	// no longer over-refund live customer money or clobber the increment. This replaces the
	// old unlocked RemainingRefundable read + separate claimRefundForProcessing + the stale
	// `order.RefundAmount + refundAmount` read-modify-write persists below.
	//   - reserved:      the amount reserved = min(req.Amount-or-full, fresh remaining); what we refund.
	//   - priorRefunded: refund_amount observed UNDER THE LOCK — the prior-cumulative basis for the
	//                    idempotency keys (replaces the stale in-memory order.RefundAmount).
	//   - fullRefund:    true iff the reservation exhausted the remaining → the caller stamps the
	//                    terminal marker (a PARTIAL must leave status/payment_status/refunded_at
	//                    untouched so the payout hold stays releasable for the remainder, #549).
	//   - won:           false ⇒ a sibling refund path claimed it first → 409.
	reserved, priorRefunded, fullRefund, won, rErr := services.ReserveRefund(database.DB, order.ID, req.Amount)
	if rErr != nil {
		services.ReleaseRefundRequestClaim(database.DB, dedupKey)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process refund"})
		return
	}
	if !won {
		services.ReleaseRefundRequestClaim(database.DB, dedupKey)
		c.JSON(http.StatusConflict, gin.H{"error": "A refund for this order is already in progress or has completed"})
		return
	}
	refundAmount := reserved
	// On any downstream gateway/wallet failure, release the reservation (revert payment_status
	// → completed AND decrement refund_amount) so a retry can re-reserve. ALWAYS releases the
	// FULL reserved amount: the wallet-at-checkout split below lowers the gateway `refundAmount`,
	// but the reservation covers the whole customer refund, so releasing only the lowered gateway
	// portion would leave refund_amount inflated by the wallet slice (#609 wallet-split gotcha).
	// #600: also drop the refund-request claim so a legit retry re-attempts (money didn't move);
	// a persisted / gateway-succeeded refund never calls this, so its claim persists → dedups.
	releaseReservation := func() {
		services.ReleaseRefundReservation(database.DB, order.ID, reserved)
		services.ReleaseRefundRequestClaim(database.DB, dedupKey)
	}

	// Release reserved daily capacity (#48) only on a FULL refund of an order that
	// hasn't been delivered yet — those dishes won't be made. Partial and
	// post-delivery refunds keep the capacity consumed. Uses the same fullRefund
	// (RemainingRefundable-based) notion as the terminal-marker decision, so a
	// partial refund after a per-line cancel can't wrongly free the remaining
	// dishes' capacity (the old `>= order.Total` double-counted per-line cancels).
	releaseCapOnRefund := fullRefund &&
		order.Status != models.OrderStatusDelivered &&
		order.Status != models.OrderStatusCancelled &&
		order.Status != models.OrderStatusRefunded
	releaseRefundCapacity := func(tx *gorm.DB) error {
		if !releaseCapOnRefund {
			return nil
		}
		return services.ReleaseOrderCapacity(tx, &order)
	}

	// Refund-to-wallet (#33): credit the customer's store credit instead of
	// reversing the gateway charge. Faster for the customer (no gateway round
	// trip) and the platform keeps the cash. The idempotency key ties the credit
	// to THIS refund instance (order + prior-refunded) so a retry can't double-credit
	// yet a legitimate second partial refund still credits (#549). Doesn't touch the
	// chef/driver splits — the original payment already settled.
	if req.ToWallet {
		// On-demand guard (refund-v2 policy): a plain à-la-carte "menu" order NEVER refunds to
		// the wallet — only meal-plan and group orders are wallet-eligible. Reject and require the
		// original payment method. Gated so behaviour is unchanged until the v2 flow is enabled.
		if services.MealPlanRefundFlowV2Active() && !services.WalletRefundEligible(database.DB, order.ID) {
			releaseReservation()
			c.JSON(http.StatusBadRequest, gin.H{"error": "This order can only be refunded to the original payment method, not the wallet"})
			return
		}
		txn, werr := services.CreditWallet(database.DB, order.CustomerID, refundAmount,
			models.WalletSourceRefund, &order.ID,
			fmt.Sprintf("Refund for order %s: %s", order.OrderNumber, req.Reason),
			refundWalletIdempotencyKey("refund", order.ID, priorRefunded), nil)
		if errors.Is(werr, services.ErrWalletCurrencyMismatch) {
			releaseReservation()
			c.JSON(http.StatusBadRequest, gin.H{"error": "This order can only be refunded to the original payment method, not the wallet"})
			return
		}
		if werr != nil {
			log.Printf("refund-to-wallet failed for order %s: %v", order.OrderNumber, werr)
			releaseReservation()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to credit wallet"})
			return
		}
		// Persist the refund and stage the order.refunded event atomically. Target
		// the row by id (not the preloaded &order struct) so we don't spuriously
		// upsert the belongs-to Chef association on a refund. #611: refund_amount was
		// already incremented atomically by ReserveRefund — never re-write it here (that
		// was the stale read-modify-write that clobbered a concurrent partial's increment).
		refundUpdates := map[string]interface{}{
			"refund_id":           "wallet:" + txn.ID.String(),
			"refund_reason":       req.Reason,
			"refund_initiated_by": initiatedBy,
		}
		if fullRefund {
			now := time.Now()
			refundUpdates["payment_status"] = models.PaymentRefunded
			refundUpdates["status"] = models.OrderStatusRefunded
			refundUpdates["refunded_at"] = &now
		} else {
			// PARTIAL (#549/#567): the claim above flipped completed→refunded as the
			// concurrency mutex; revert it so the payout hold stays releasable and
			// sequential partial goodwill refunds can proceed. Leave status/refunded_at unset.
			refundUpdates["payment_status"] = models.PaymentCompleted
		}
		persistErr := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&models.Order{}).Where("id = ?", order.ID).Updates(refundUpdates).Error; err != nil {
				return err
			}
			if err := releaseRefundCapacity(tx); err != nil {
				return err
			}
			if err := services.ReverseOrderLoyalty(tx, order.ID); err != nil {
				return err
			}
			return services.EnqueueEvent(tx, "orders.refunded", "order.refunded", userID, map[string]interface{}{
				"order_id": order.ID.String(), "order_number": order.OrderNumber,
				"refund_amount": refundAmount, "reason": req.Reason, "initiated_by": initiatedBy,
				"refund_id": "wallet:" + txn.ID.String(), "provider": "wallet",
			})
		})
		if persistErr != nil {
			log.Printf("Failed to persist wallet refund + event for order %s: %v", order.ID, persistErr)
			services.CaptureBackgroundError(persistErr)
			// #602: do NOT release the reservation on a persist failure. services.ReserveRefund
			// already committed `refund_amount += reserved` in its own tx BEFORE the wallet
			// credit, so on a persist failure refund_amount is CORRECT (the customer got the
			// credit). Decrementing it back (the old releaseReservation) would ERASE a refund
			// that actually happened → the next distinct refund over-refunds and collides the
			// amount-based idempotency key (the gateway rejects → stuck; wallet silently
			// under-credits). The money-safe state is to leave the order STUCK at refunded with
			// the ledger correct; reconcileStuckRefunds finalizes it (payment_status=refunded
			// AND refunded_at IS NULL is the stuck-mid-refund signal). Same for FULL — its
			// unconditional cross-guard below keeps the payout blocked meanwhile.
		}
		// Cross-guard the payout hold (#457/#549/#568): a FULL refund drives the whole
		// hold to withheld/reversed (unconditional); a PARTIAL refund claws back only
		// the refunded portion from the chef's transfer and leaves the hold releasable,
		// gated on the refund having persisted so a retry can't double-claw. #611: claw the
		// full RESERVED amount (what the customer was refunded), not a wallet-split-lowered
		// value — here they are equal (the to-wallet branch never splits), but keeping
		// `reserved` matches the gateway branch + RefundOrder. Best-effort — never change the response.
		if hErr := crossGuardRefundHold(order.ID, reserved, req.Reason, fullRefund, persistErr == nil); hErr != nil {
			log.Printf("payout cross-guard failed for wallet-refunded order %s: %v", order.ID, hErr)
			services.CaptureBackgroundError(hErr)
		}
		services.LogSystemAudit(c, "order.refund.to_wallet", "order", order.ID.String(), nil, map[string]any{
			"amount": refundAmount, "walletTxnId": txn.ID.String(), "reason": req.Reason, "initiatedBy": initiatedBy,
		})
		c.JSON(http.StatusOK, gin.H{
			"message":             "Refund credited to wallet",
			"refundAmount":        refundAmount,
			"provider":            "wallet",
			"walletTransactionId": txn.ID,
		})
		return
	}

	provider := models.NormalizeProvider(order.PaymentProvider)

	// Wallet-at-checkout refunds (#141): a wallet-funded order only captured
	// (Total − WalletApplied) at the gateway, so the gateway can't refund more than
	// that. Re-credit the wallet-covered slice as store credit and cap the gateway
	// refund to the captured amount. NOTE: direct-transfer top-ups
	// (settleWalletTopUps) are NOT auto-reversed by the gateway's split the way
	// payment-linked transfers are — reversing them needs a transfer-reversal call,
	// tracked for the sandbox-verification follow-up before this flag goes live.
	if order.WalletApplied > 0 && provider != "wallet" {
		capture := order.Total - order.WalletApplied
		if refundAmount > capture {
			walletPortion := refundAmount - capture
			if _, werr := services.CreditWallet(database.DB, order.CustomerID, walletPortion,
				models.WalletSourceRefund, &order.ID,
				fmt.Sprintf("Wallet-portion refund for order %s: %s", order.OrderNumber, req.Reason),
				refundWalletIdempotencyKey("refund-wallet", order.ID, priorRefunded), nil); werr != nil {
				log.Printf("wallet-portion re-credit failed order=%s: %v", order.OrderNumber, werr)
				services.CaptureBackgroundError(werr)
			}
			refundAmount = capture
		}
	}

	// The atomic reserve (completed→refunded + refund_amount increment) + releaseReservation
	// were taken above, before the to-wallet / gateway split (#567/#611), so both paths
	// serialize concurrent double-submits under a row lock. The gateway CreateRefund below
	// also carries the #574 idempotency key, but this reserve is what stops two concurrent
	// requests both reserving + issuing a real gateway refund.
	var refundID, refundStatus string

	switch provider {
	case models.PaymentProviderWallet:
		// Full-wallet order (no gateway payment): the entire refund returns as
		// store credit.
		txn, werr := services.CreditWallet(database.DB, order.CustomerID, refundAmount,
			models.WalletSourceRefund, &order.ID,
			fmt.Sprintf("Refund for order %s: %s", order.OrderNumber, req.Reason),
			refundWalletIdempotencyKey("refund", order.ID, priorRefunded), nil)
		if werr != nil {
			log.Printf("wallet-order refund failed order=%s: %v", order.OrderNumber, werr)
			releaseReservation()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to credit wallet"})
			return
		}
		refundID = "wallet:" + txn.ID.String()
		refundStatus = "processed"
	case models.PaymentProviderCashfree:
		if order.GatewayOrderID == "" {
			// Cashfree refunds are issued against the ORDER, not the payment — so
			// the gateway order id is what's required here.
			releaseReservation()
			c.JSON(http.StatusBadRequest, gin.H{"error": "No Cashfree payment found for this order"})
			return
		}
		cf := services.GetCashfreeFor(order.Mode)
		if cf == nil {
			releaseReservation()
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Payment gateway not configured"})
			return
		}
		r, err := cf.CreateRefund(order.GatewayOrderID, &services.CashfreeRefundRequest{
			AmountPaise: services.CashfreeAmountFromPaise(services.ToPaise(refundAmount)),
			Note:        fmt.Sprintf("refund-%s: %s", order.OrderNumber, req.Reason),
			// Same prior-refunded basis as every other branch (#611): the atomic
			// reserve serializes concurrent submits, and a retry re-derives this key
			// so Cashfree dedups it — here natively, since the key becomes the
			// refund_id itself rather than a header. #574.
			IdempotencyKey: services.RefundPartialIdempotencyKey(order.ID, services.ToPaise(priorRefunded)),
			// Stated explicitly so the vendor's share is reversed the same way
			// whether or not Cashfree's proportional debiting is on. See
			// BuildRefundSplits.
			Splits: services.BuildRefundSplits(&order, services.ToPaise(priorRefunded), services.ToPaise(refundAmount)),
		})
		if err != nil {
			log.Printf("Failed to create Cashfree refund for order %s: %v", order.OrderNumber, err)
			releaseReservation()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process refund"})
			return
		}
		refundID = r.RefundID
		refundStatus = services.PlatformRefundStatus(r.RefundStatus)
	case models.PaymentProviderStripe:
		if order.StripePaymentIntentID == "" {
			releaseReservation()
			c.JSON(http.StatusBadRequest, gin.H{"error": "No Stripe payment found for this order"})
			return
		}
		st := services.StripeForOrder(&order)
		if st == nil {
			releaseReservation()
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Stripe gateway not configured"})
			return
		}
		refundCurrency := strings.ToLower(order.Currency)
		if refundCurrency == "" {
			refundCurrency = services.CurrencyForCountry(order.Chef.PayoutCountry)
		}
		r, err := services.SendStripeRefund(database.DB, st, order.OrderNumber, order.StripePaymentIntentID, models.RefundTransaction{
			OrderID: order.ID, Amount: refundAmount, CurrencyCode: strings.ToUpper(refundCurrency), Reason: req.Reason, Actor: initiatedBy,
			IdempotencyKey: services.RefundPartialIdempotencyKey(order.ID, services.ToPaise(priorRefunded)),
		})
		if errors.Is(err, services.ErrRefundUnconfirmed) {
			log.Printf("Stripe refund unconfirmed for order %s: %v", order.OrderNumber, err)
			c.JSON(http.StatusAccepted, gin.H{"message": "Refund is awaiting confirmation from Stripe", "status": "pending"})
			return
		}
		if err != nil {
			log.Printf("Failed to create Stripe refund for order %s: %v", order.OrderNumber, err)
			releaseReservation()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process refund"})
			return
		}
		refundID = r.ID
		refundStatus = r.Status
	default:
		// A retired-gateway row is the only way to land here since #1086 — there is
		// no client left to refund it on, and all of them are already refunded.
		releaseReservation()
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "No refundable gateway payment for this order"})
		return
	}

	// Persist the refund and stage the order.refunded event atomically. Target the
	// row by id (not the preloaded &order struct) so a refund doesn't spuriously
	// upsert the belongs-to Chef association. #611: refund_amount was already incremented
	// atomically by ReserveRefund — never re-write it here (the stale read-modify-write
	// that clobbered a concurrent partial's increment).
	refundUpdates := map[string]interface{}{
		"refund_id":           refundID,
		"refund_reason":       req.Reason,
		"refund_initiated_by": initiatedBy,
	}
	if fullRefund {
		now := time.Now()
		refundUpdates["payment_status"] = models.PaymentRefunded
		refundUpdates["status"] = models.OrderStatusRefunded
		refundUpdates["refunded_at"] = &now
	} else {
		// PARTIAL (#549): the reserve above flipped completed→refunded only to serialize
		// the gateway round-trip. Revert it to completed and leave status/refunded_at
		// untouched so the chef's hold stays releasable for the remainder.
		refundUpdates["payment_status"] = models.PaymentCompleted
	}
	persistErr := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Order{}).Where("id = ?", order.ID).Updates(refundUpdates).Error; err != nil {
			return err
		}
		if err := releaseRefundCapacity(tx); err != nil {
			return err
		}
		if err := services.ReverseOrderLoyalty(tx, order.ID); err != nil {
			return err
		}
		return services.EnqueueEvent(tx, "orders.refunded", "order.refunded", userID, map[string]interface{}{
			"order_id":      order.ID.String(),
			"order_number":  order.OrderNumber,
			"refund_amount": refundAmount,
			"reason":        req.Reason,
			"initiated_by":  initiatedBy,
			"refund_id":     refundID,
			"provider":      provider,
		})
	})
	if persistErr != nil {
		log.Printf("Failed to persist refund + event for order %s: %v", order.ID, persistErr)
		services.CaptureBackgroundError(persistErr)
	}
	// Cross-guard the payout hold (#457/#549/#568): FULL → withhold/reverse the whole
	// hold (unconditional); PARTIAL → claw back only the refunded portion, leave the
	// hold releasable, gated on the refund having persisted so a retry can't double-claw.
	// #611: claw the full RESERVED amount = what the customer was refunded in total, NOT the
	// `refundAmount` the wallet-at-checkout split lowered to the gateway `capture` portion —
	// the wallet-re-credited portion is also money returned to the customer that must come out
	// of the chef's held transfer, so clawing only `capture` under-claws the chef (platform
	// eats the wallet portion). Best-effort — never change the HTTP response.
	if hErr := crossGuardRefundHold(order.ID, reserved, req.Reason, fullRefund, persistErr == nil); hErr != nil {
		log.Printf("payout cross-guard failed for refunded order %s: %v", order.ID, hErr)
		services.CaptureBackgroundError(hErr)
	}
	// #885: the payment gateway's transaction-fee loss on a CHEF-INITIATED Cashfree refund,
	// recovered from the chef through the same best-effort mechanism the chef_order_cancel.go
	// paths use. Admin-initiated refunds never levy (decision 1 — ambiguous fault, and a wrong
	// levy takes real money from a chef); non-Cashfree providers never levy (decision-locked
	// Cashfree-only scope). refundAmount here is READ AFTER the wallet-at-checkout capping
	// logic above has already possibly lowered it — that final, capped value is exactly the
	// amount sent to Cashfree, which is the correct basis (not the raw requested amount).
	if provider == models.PaymentProviderCashfree && initiatedBy == "chef" {
		if fp, fErr := services.LevyGatewayFeePenalty(database.DB, order.ChefID, userID, order.ID,
			order.OrderNumber, models.PaymentProviderCashfree, refundAmount,
			services.RefundPartialIdempotencyKey(order.ID, services.ToPaise(priorRefunded))); fErr != nil {
			log.Printf("initiate refund: gateway-fee levy failed for order %s: %v", order.OrderNumber, fErr)
			services.CaptureBackgroundError(fErr)
		} else if fp != nil {
			services.LogAudit(c, "chef.penalty.levy", "chef_penalty", fp.ID.String(), nil,
				gin.H{"orderId": order.ID.String(), "amount": fp.Amount, "kind": "gateway_fee"})
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message":      "Refund initiated",
		"refundId":     refundID,
		"refundAmount": refundAmount,
		"status":       refundStatus,
		"provider":     provider,
	})
}

// confirmMealPlanAdvanceFromWebhook is the payment.captured fallback for a meal-plan
// ADVANCE order — its gateway order id lives on meal_plans, not orders, so the regular
// order UPDATE above never matches it. It confirms the plan + holds the chef payouts
// durably server-side, so a lost client verify-payment (e.g. the RN checkout SDK
// returning dismiss on the success auto-redirect) can't strand a captured advance.
// Returns confirmed=true only on the transition it performed; (false, nil) when there
// is no pending meal-plan advance for this order (the common case: a regular order
// that was already completed). Errors are transient so the webhook layer redelivers.
func (h *PaymentHandler) confirmMealPlanAdvanceFromWebhook(orderID string) (bool, error) {
	if !services.MealPlanEscrowActive() {
		return false, nil
	}
	var plan models.MealPlan
	err := database.DB.Preload("Days").
		Where("gateway_order_id = ? AND status = ?", orderID, models.MealPlanAwaitingCustomer).
		First(&plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil // not a pending meal-plan advance — nothing to do
	}
	if err != nil {
		return false, err
	}
	// ConfirmMealPlanAdvance manages its own confirm tx + holds payouts outside it.
	return services.ConfirmMealPlanAdvance(database.DB, &plan)
}

// confirmFssaiRequestFromWebhook is the payment-captured fallback for an FSSAI
// filing request — its gateway order id lives on fssai_requests, so the order
// UPDATE never matches it.
//
// Without this the request is confirmed ONLY when the chef returns from the
// hosted checkout. A chef who pays and closes the browser leaves us holding
// their money against a request that was never submitted, never emailed to
// onboarding, and invisible in the admin queue (which hides unpaid drafts).
//
// Returns confirmed=true only for the transition it performed. Errors are
// transient so the webhook layer redelivers.
func (h *PaymentHandler) confirmFssaiRequestFromWebhook(orderID, paymentID, mode string) (bool, error) {
	var req models.FssaiRequest
	err := database.DB.Preload("Documents").
		Where("gateway_order = ? AND status = ? AND mode = ?",
			orderID, models.FssaiAwaitingPayment, mode).
		First(&req).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil // not a pending FSSAI request — nothing to do
	}
	if err != nil {
		return false, err
	}
	// Checkout refuses to mint an order until the documents are attached, so
	// this should be unreachable. If it ever fires we are holding money for a
	// request we cannot file, which is a person's problem to fix, not a retry's.
	if req.NeedsDocuments() {
		log.Printf("FSSAI request %s: PAID (payment %s) but documents are missing — needs manual follow-up",
			req.ID, paymentID)
		return false, nil
	}
	// Idempotent: the status guard lives in MarkFssaiPaid's WHERE clause, so a
	// webhook racing the chef's own confirm settles on one submission and one
	// onboarding email.
	if err := services.MarkFssaiPaid(database.DB, &req, paymentID); err != nil {
		return false, err
	}
	return true, nil
}

// StripeWebhook handles Stripe webhook events.
// POST /webhooks/stripe (no auth — verified via Stripe-Signature HMAC).
//
// Only the event types relevant to our order lifecycle are handled;
// everything else is acknowledged with 200 so Stripe stops retrying.
func (h *PaymentHandler) StripeWebhook(c *gin.Context) {
	slot, valid := stripeCredentialSlot(c.Query("mode"))
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Stripe credential slot"})
		return
	}
	market := strings.ToUpper(strings.TrimSpace(c.Query("market")))
	if market != "" && market != "AU" && market != "NZ" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Unsupported Stripe market"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read body"})
		return
	}

	signature := c.GetHeader("Stripe-Signature")
	connect := c.Query("connect") == "1"
	var authenticated bool
	var merchant string
	var merchantKitchen uuid.UUID
	if c.Query("merchant") == "1" {
		if connect || market == "" || c.Query("mode") != "live" {
			c.AbortWithStatus(422)
			return
		}
		if values, selected := c.Request.URL.Query()["kitchen"]; selected {
			if len(values) != 1 {
				c.AbortWithStatus(422)
				return
			}
			merchantKitchen, err = uuid.Parse(values[0])
			if err != nil || merchantKitchen == uuid.Nil || services.KitchenBound(merchantKitchen) {
				c.AbortWithStatus(422)
				return
			}
			merchant, body, err = services.OwnerStripeEvent(c.Request.Context(), merchantKitchen, market, body, signature)
			if err != nil {
				c.AbortWithStatus(503)
				return
			}
		} else {
			merchant = services.AuthenticateKitchenEvent(market, body, signature)
		}
		authenticated = merchant != ""
	} else if connect {
		authenticated = services.VerifyConnectSignature(slot, market, body, signature)
	} else {
		authenticated = services.VerifyStripeWebhookSignatureFor(slot, body, signature, market)
	}
	if !authenticated {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid signature"})
		return
	}

	var event struct {
		Account string `json:"account"`
		Livemode *bool  `json:"livemode"`
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object json.RawMessage `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid payload"})
		return
	}

	if market != "" {
		if event.Livemode == nil || *event.Livemode != (slot == models.ChefModeLive) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Stripe event environment mismatch"})
			return
		}
		var object struct {
			Currency string `json:"currency"`
			Country  string `json:"country"`
		}
		if err := json.Unmarshal(event.Data.Object, &object); err != nil {
			c.JSON(400, gin.H{"error": "Invalid event object"})
			return
		}
		// The shared Stripe sandbox delivers each event to both signed destinations.
		// Acknowledge foreign events before looking up any order.
		if connect && slot == models.ChefModeTest && services.ValidStripeAccount(event.Account) {
			foreignAccount := event.Type == "account.updated" && object.Country != "" && object.Country != market
			foreignPayment := event.Type != "account.updated" && object.Currency != "" &&
				!strings.EqualFold(object.Currency, services.CurrencyForCountry(market))
			if foreignAccount || foreignPayment {
				c.JSON(http.StatusOK, gin.H{"status": "ignored"})
				return
			}
		}
		switch event.Type {
		case "account.updated":
			if object.Country != market {
				c.JSON(422, gin.H{"error": "Stripe event country mismatch"})
				return
			}
		case "payment_intent.succeeded", "payment_intent.payment_failed", "charge.refunded",
			"refund.created", "refund.updated", "refund.failed",
			"charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
			if !strings.EqualFold(object.Currency, services.CurrencyForCountry(market)) {
				c.JSON(422, gin.H{"error": "Stripe event currency mismatch"})
				return
			}
		}
	}
	if (connect && !services.ValidStripeAccount(event.Account)) || (!connect && event.Account != "" && event.Type != "account.updated") {
		c.AbortWithStatus(http.StatusUnprocessableEntity)
		return
	}
	if merchant != "" {
		if event.Account != "" || event.Type == "account.updated" {
			c.AbortWithStatus(422)
			return
		}
		event.Account = merchant
	}
	owned, err := stripeEventOwner(database.DB.WithContext(c.Request.Context()), event.Type, event.Account, slot, market, event.Data.Object, merchantKitchen)
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	if !owned {
		c.JSON(http.StatusOK, gin.H{"status":"ignored"})
		return
	}
	log.Printf("Stripe webhook received: %s (%s)", event.Type, event.ID)

	switch event.Type {
	case "payment_intent.succeeded":
		if err := h.confirmStripeEvent(c.Request.Context(), event.Account, event.Data.Object); err != nil {
			log.Printf("Stripe webhook %s failed: %v", event.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Payment event could not be processed"})
			return
		}
	case "payment_intent.payment_failed":
		if err := h.handleStripePaymentFailed(event.Data.Object); err != nil {
			log.Printf("Stripe webhook %s failed: %v", event.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Payment event could not be processed"})
			return
		}
	case "charge.refunded", "refund.created", "refund.updated", "refund.failed":
		if connect || merchant != "" {
			if err := syncMerchantRefund(c.Request.Context(), database.DB, event.Account, event.Data.Object); err != nil {
				c.AbortWithStatus(http.StatusInternalServerError)
				return
			}
			break
		}
		handle := h.handleStripeRefund
		if event.Type == "charge.refunded" {
			handle = h.handleStripeChargeRefunded
		}
		if err := handle(event.Data.Object); err != nil {
			log.Printf("Stripe webhook %s failed: %v", event.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Refund event could not be processed"})
			return
		}
	case "charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
		var dispute services.StripeDispute
		err := json.Unmarshal(event.Data.Object, &dispute)
		if err == nil {
			err = services.ApplyStripeDispute(database.DB, dispute)
		}
		if err != nil {
			log.Printf("Stripe webhook %s failed: %v", event.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Dispute event could not be processed"})
			return
		}
	case "account.updated":
		if err := h.handleStripeAccountUpdated(event.Data.Object); err != nil {
			log.Printf("Stripe webhook %s failed: %v", event.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Account event could not be processed"})
			return
		}
	default:
		log.Printf("Unhandled Stripe webhook event: %s", event.Type)
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *PaymentHandler) handleStripePaymentSucceeded(ctx context.Context, obj json.RawMessage) error {
	return h.confirmStripeEvent(ctx, "", obj)
}

func (h *PaymentHandler) confirmStripeEvent(ctx context.Context, account string, obj json.RawMessage) error {
	// Stripe signs the account on the event envelope, outside data.object.
	pi := services.StripePaymentIntent{AccountContext: account}
	if err := json.Unmarshal(obj, &pi); err != nil {
		return fmt.Errorf("parse stripe payment intent: %w", err)
	}
	if pi.ID == "" {
		return fmt.Errorf("missing stripe payment intent id")
	}
	var order models.Order
	if err := database.DB.WithContext(ctx).Where("stripe_payment_intent_id = ? AND payment_provider = ?", pi.ID, models.PaymentProviderStripe).First(&order).Error; err != nil {
		return fmt.Errorf("load stripe order: %w", err)
	}
	if err := services.ValidateStripeOrderPayment(&order, &pi); err != nil {
		return err
	}
	// The webhook includes eligible methods, not the method actually charged.
	if order.StripeDirectAccount != "" || len(pi.PaymentMethodTypes) > 0 {
		st := h.stripePayments(&order)
		if st == nil {
			return errors.New("missing Stripe gateway")
		}
		current, err := st.FetchPaymentIntent(ctx, pi.ID)
		if err != nil || current == nil || current.Method == "" {
			return errors.New("could not confirm Stripe payment method")
		}
		pi = *current
	}
	_, err := services.CompleteStripeOrder(ctx, database.DB, &order, &pi)
	return err
}

func (h *PaymentHandler) handleStripePaymentFailed(obj json.RawMessage) error {
	var pi services.StripePaymentIntent
	if err := json.Unmarshal(obj, &pi); err != nil {
		return fmt.Errorf("parse stripe payment intent: %w", err)
	}
	if strings.TrimSpace(pi.ID) == "" || pi.Currency == "" {
		return errors.New("missing Stripe payment intent ID or currency")
	}
	mode := models.ChefModeTest
	if pi.Livemode {
		mode = models.ChefModeLive
	}
	match := "stripe_payment_intent_id = ? AND payment_provider = ? AND mode = ? AND currency = ?"
	args := []any{pi.ID, models.PaymentProviderStripe, mode, strings.ToUpper(pi.Currency)}

	// Guarded: only transition from a non-terminal state (#563 — was UNCONDITIONAL and
	// could overwrite a completed/refunded order on an out-of-order/duplicate delivery).
	res := database.DB.Model(&models.Order{}).
		Where(match, args...).Where("payment_status = ?", models.PaymentPending).
		Update("payment_status", models.PaymentFailed)
	if res.Error != nil {
		return fmt.Errorf("record stripe payment failure %s: %w", pi.ID, res.Error)
	}
	// Single transition only, so a redelivery can't notify twice (#notify-money).
	if res.RowsAffected > 0 {
		var ord models.Order
		if err := database.DB.Select("id").
			Where(match, args...).First(&ord).Error; err == nil {
			services.NotifyPaymentFailed(database.DB, ord.ID, "payment failed")
		}
	}
	return nil
}

// handleStripeAccountUpdated syncs the cached capability flags on the chef
// profile whenever Stripe signals a Connect account change. Keeps the
// CreateOrderPayment guard (StripeChargesEnabled) accurate without needing
// a Stripe round-trip on every order.
func (h *PaymentHandler) handleStripeAccountUpdated(obj json.RawMessage) error {
	var acct struct {
		ID      string `json:"id"`
		Charges bool   `json:"charges_enabled"`
		Payouts bool   `json:"payouts_enabled"`
		Country string `json:"country"`
	}
	if err := json.Unmarshal(obj, &acct); err != nil {
		return fmt.Errorf("parse stripe account: %w", err)
	}
	if acct.ID == "" || (acct.Country != "AU" && acct.Country != "NZ") {
		return nil
	}
	log.Printf("Stripe account.updated: %s (charges=%v, payouts=%v)", acct.ID, acct.Charges, acct.Payouts)

	if err := database.DB.Model(&models.ChefProfile{}).
		Where("stripe_account_id = ? AND payout_country = ?", acct.ID, acct.Country).
		Updates(map[string]interface{}{
			"stripe_charges_enabled": acct.Charges,
			"stripe_payouts_enabled": acct.Payouts,
		}).Error; err != nil {
		return fmt.Errorf("sync chef stripe account: %w", err)
	}
	if err := database.DB.Model(&models.DeliveryPartner{}).Where("stripe_account_id=? AND payout_country=?", acct.ID, acct.Country).Updates(map[string]any{"stripe_charges_enabled": acct.Charges, "stripe_payouts_enabled": acct.Payouts}).Error; err != nil {
		return fmt.Errorf("sync driver stripe account: %w", err)
	}
	return nil
}

// handleStripeRefund handles refund.updated where the top-level object IS a
// Refund with payment_intent at the root.
func (h *PaymentHandler) handleStripeRefund(obj json.RawMessage) error {
	var r stripeRefundEvent
	if err := json.Unmarshal(obj, &r); err != nil {
		return fmt.Errorf("parse stripe refund: %w", err)
	}
	return applyStripeRefund(r.PaymentIntent, r.ID, r.Status)
}

type stripeRefundEvent struct {
	ID            string `json:"id"`
	PaymentIntent string `json:"payment_intent"`
	Status        string `json:"status"`
}

// refunded_at means money returned: set on success, cleared if that refund later fails.
func applyStripeRefund(intentID, refundID, status string) error {
	if intentID == "" || refundID == "" {
		return nil
	}
	query := database.DB.Model(&models.Order{}).Where("stripe_payment_intent_id = ?", intentID)
	var updates map[string]interface{}
	switch status {
	case "succeeded":
		var order models.Order
		if err := database.DB.Select("total", "refund_amount").Where("stripe_payment_intent_id = ?", intentID).Limit(1).Find(&order).Error; err != nil {
			return err
		}
		updates = map[string]interface{}{"refund_id": refundID}
		// A known partial keeps the order payable; an unknown amount (dashboard refund) stays conservative.
		if order.RefundAmount <= 0 || services.ToPaise(order.RefundAmount) >= services.ToPaise(order.Total) {
			now := time.Now()
			updates["refunded_at"] = &now
		}
	case "failed", "canceled":
		log.Printf("ALERT: Stripe refund %s %s (payment_intent %s)", refundID, status, intentID)
		query = query.Where("refund_id = ?", refundID)
		updates = map[string]interface{}{"refunded_at": nil}
	default:
		return nil
	}
	if err := query.Updates(updates).Error; err != nil {
		return fmt.Errorf("record stripe refund %s: %w", refundID, err)
	}
	return nil
}

func (h *PaymentHandler) handleStripeChargeRefunded(obj json.RawMessage) error {
	var ch struct {
		ID            string `json:"id"`
		PaymentIntent string `json:"payment_intent"`
		Refunded      bool   `json:"refunded"`
		Refunds       struct {
			Data []struct {
				ID     string `json:"id"`
				Amount int    `json:"amount"`
				Status string `json:"status"`
			} `json:"data"`
		} `json:"refunds"`
	}
	if err := json.Unmarshal(obj, &ch); err != nil {
		return fmt.Errorf("parse stripe charge: %w", err)
	}
	if ch.PaymentIntent == "" || len(ch.Refunds.Data) == 0 {
		return nil
	}
	latest := ch.Refunds.Data[len(ch.Refunds.Data)-1]
	log.Printf("Stripe charge.refunded: charge=%s pi=%s refund=%s status=%s",
		ch.ID, ch.PaymentIntent, latest.ID, latest.Status)

	return applyStripeRefund(ch.PaymentIntent, latest.ID, latest.Status)
}
