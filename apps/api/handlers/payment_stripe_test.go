package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

type stripeGatewayStub struct {
	intent      *services.StripePaymentIntent
	created     []*services.StripePaymentIntentRequest
	onFetch     func()
	settlements []string
	replacement *services.StripePaymentIntent
	cancelErr   error
}

func (s *stripeGatewayStub) CreatePaymentIntent(_ context.Context, req *services.StripePaymentIntentRequest) (*services.StripePaymentIntent, error) {
	s.created = append(s.created, req)
	if s.replacement != nil {
		return s.replacement, nil
	}
	return s.intent, nil
}
func (s *stripeGatewayStub) FetchPaymentIntent(context.Context, string) (*services.StripePaymentIntent, error) {
	if s.onFetch != nil {
		s.onFetch()
	}
	return s.intent, nil
}
func (s *stripeGatewayStub) CancelPaymentIntent(_ context.Context, id string) (*services.StripePaymentIntent, error) {
	s.settlements = append(s.settlements, id)
	if s.cancelErr != nil {
		return nil, s.cancelErr
	}
	result := *s.intent
	result.Status = "canceled"
	return &result, nil
}
func (s *stripeGatewayStub) GetPublishableKey() string { return "pk_test_fixture" }
func (s *stripeGatewayStub) IsTestMode() bool          { return true }

func TestStripePlannedMarketRejectsLiveCheckout(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU', stripe_account_id = 'acct_vendor', stripe_charges_enabled = 1 WHERE id = ?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'live', commission_rate = 10 WHERE id = ?", orderID).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_live", Amount: 5000, Currency: "aud", Status: "requires_payment_method", ClientSecret: "fixture"}}
	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regCreate(r, h) }, nil)
	require.Equal(t, 503, response.Code, response.Body.String())
	require.Empty(t, stub.created)
}

func TestStripeVerifyDoesNotReportSuccessWhenCommitFails(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	setStripeIntent(t, db, orderID, "pi_verify")
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'NZD', mode = 'test' WHERE id = ?", orderID).Error)
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_outbox BEFORE INSERT ON outbox_events BEGIN SELECT RAISE(FAIL, 'outbox unavailable'); END`).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_verify", Amount: 5000, AmountReceived: 5000, Currency: "nzd", Status: "succeeded"}}
	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/verify", func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		regVerify(r, h)
	}, map[string]string{"stripePaymentIntentId": "pi_verify"})
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	require.Equal(t, "pending", paymentStatusOf(t, db, orderID))
}

func TestStripeVerifyAPIAuthenticatesAndCompletesExactlyOnce(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	other := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	setStripeIntent(t, db, orderID, "pi_verified")
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'test' WHERE id = ?", orderID).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_verified", Amount: 5000, AmountReceived: 5000, Currency: "aud", Status: "succeeded"}}
	register := func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regVerify(r, h) }
	path := "/payments/order/" + orderID.String() + "/verify"
	body := map[string]string{"stripePaymentIntentId": "pi_verified"}
	response := callPay(other, http.MethodPost, path, register, body)
	require.Equal(t, 404, response.Code)
	require.Equal(t, "pending", paymentStatusOf(t, db, orderID))
	for i := 0; i < 2; i++ {
		response = callPay(customer, http.MethodPost, path, register, body)
		require.Equal(t, 200, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), `"status":"completed"`)
	}
	require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
	require.EqualValues(t, 1, countOutbox(t, db, services.SubjectChefNewOrder))
}

func TestStripeVerifyDoesNotReportCompletedAfterConcurrentRefund(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	setStripeIntent(t, db, orderID, "pi_refund_race")
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_refund_race", Amount: 5000, AmountReceived: 5000, Currency: "inr", Status: "succeeded", Livemode: true}, onFetch: func() {
		require.NoError(t, db.Exec("UPDATE orders SET payment_status = 'refunded' WHERE id = ?", orderID).Error)
	}}
	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/verify", func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regVerify(r, h) }, map[string]string{"stripePaymentIntentId": "pi_refund_race"})
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	require.Equal(t, "refunded", paymentStatusOf(t, db, orderID))
	require.Zero(t, countOutbox(t, db, "orders.paid"))
}

func TestStripeCreateDoesNotExposeIntentWhenPersistenceFails(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payment_provider = 'stripe', payout_country = 'AU', stripe_account_id = 'acct_vendor', stripe_charges_enabled = 1 WHERE id = ?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'test', commission_rate = 10 WHERE id = ?", orderID).Error)
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_intent BEFORE UPDATE OF stripe_payment_intent_id ON orders BEGIN SELECT RAISE(FAIL, 'write unavailable'); END`).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_created", OnBehalfOf: "acct_vendor", Amount: 5000, Currency: "aud", Status: "requires_payment_method", ClientSecret: "fixture_secret"}}
	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		regCreate(r, h)
	}, nil)
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "fixture_secret")
	require.Empty(t, orderColumn(t, db, orderID, "stripe_payment_intent_id"))
}

func TestStripeCreateReusesStoredIntent(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU', stripe_account_id = 'acct_vendor', stripe_charges_enabled = 1 WHERE id = ?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'test', commission_rate = 10 WHERE id = ?", orderID).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_created", OnBehalfOf: "acct_vendor", Amount: 5000, Currency: "aud", Status: "requires_payment_method", ClientSecret: "fixture_secret"}}
	register := func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regCreate(r, h) }
	for i := 0; i < 2; i++ {
		response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", register, nil)
		require.Equal(t, 200, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), `"stripePaymentIntentId":"pi_created"`)
	}
	require.Len(t, stub.created, 1, "retry fetches the stored intent, never creates another")
	require.Equal(t, "fe3dr-order-"+orderID.String(), stub.created[0].IdempotencyKey)
}

func TestStripeCreateKeepsChefShareWhenWeeklyPayoutsAreOn(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.ChefStripePayout{}))
	previous := config.AppConfig
	config.AppConfig = &config.Config{StripeWeeklyPayouts: true}
	t.Cleanup(func() { config.AppConfig = previous })
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU', stripe_account_id = 'acct_vendor', stripe_charges_enabled = 1 WHERE id = ?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'test', commission_rate = 10 WHERE id = ?", orderID).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_created", OnBehalfOf: "acct_vendor", Amount: 5000, Currency: "aud", Status: "requires_payment_method", ClientSecret: "fixture_secret"}}

	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		regCreate(r, h)
	}, nil)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.True(t, stub.created[0].DeferTransfer)
	require.True(t, services.IsChefTransferDeferred(db, orderID))
}

func TestStripeCreateRejectsUnsupportedCreditWithoutCharging(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU', stripe_account_id = 'acct_vendor', stripe_charges_enabled = 1 WHERE id = ?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'test', commission_rate = 10 WHERE id = ?", orderID).Error)
	stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_credit", Amount: 5000, Currency: "aud", Status: "requires_payment_method", ClientSecret: "fixture_secret"}}
	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regCreate(r, h) }, map[string]bool{"useWallet": true})
	require.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
	require.Empty(t, stub.created)
}

func TestStripeSuccessRejectsUnderpayment(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	setStripeIntent(t, db, orderID, "pi_underpaid")
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD' WHERE id = ?", orderID).Error)
	payload, err := json.Marshal(services.StripePaymentIntent{
		ID: "pi_underpaid", Livemode: true, Amount: 100, Currency: "aud", Status: "succeeded",
	})
	require.NoError(t, err)
	(&PaymentHandler{}).handleStripePaymentSucceeded(t.Context(), payload)
	require.Equal(t, "pending", paymentStatusOf(t, db, orderID))
	require.Zero(t, countOutbox(t, db, "orders.paid"))
}

func TestStripeSuccessCommitsPaymentAndOutboxTogether(t *testing.T) {
	for _, failOutbox := range []bool{false, true} {
		t.Run(map[bool]string{false: "duplicate emits once", true: "outbox failure rolls back"}[failOutbox], func(t *testing.T) {
			db := setupPayDB(t)
			customer := payUser(t, db, "customer")
			chef := payChef(t, db, payUser(t, db, "chef"))
			orderID := payOrder(t, db, customer, chef, "pending", 500, "", "")
			setStripeIntent(t, db, orderID, "pi_atomic")
			if failOutbox {
				require.NoError(t, db.Exec(`CREATE TRIGGER reject_outbox BEFORE INSERT ON outbox_events BEGIN SELECT RAISE(FAIL, 'outbox unavailable'); END`).Error)
			}
			h := &PaymentHandler{}
			h.handleStripePaymentSucceeded(t.Context(), stripeIntentPayload(t, "pi_atomic"))
			h.handleStripePaymentSucceeded(t.Context(), stripeIntentPayload(t, "pi_atomic"))
			if failOutbox {
				require.Equal(t, "pending", paymentStatusOf(t, db, orderID))
				require.Zero(t, countOutbox(t, db, services.SubjectChefNewOrder))
			} else {
				require.Equal(t, "completed", paymentStatusOf(t, db, orderID))
				require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
				require.EqualValues(t, 1, countOutbox(t, db, services.SubjectChefNewOrder))
				require.EqualValues(t, 1, countOutbox(t, db, services.SubjectPaymentSuccess))
			}
		})
	}
}

func TestStripeApplicationFeePreservesSharedCommissionBasis(t *testing.T) {
	for _, tc := range []struct{ country, currency string }{{"AU", "AUD"}, {"NZ", "NZD"}} {
		t.Run(tc.country, func(t *testing.T) {
			db := setupPayDB(t)
			customer := payUser(t, db, "customer")
			chef := payChef(t, db, payUser(t, db, "chef"))
			orderID := payOrder(t, db, customer, chef, "pending", 120, "", "")
			require.NoError(t, db.Exec("UPDATE chef_profiles SET payment_provider='stripe', payout_country=?, stripe_account_id='acct_vendor', stripe_charges_enabled=1 WHERE id=?", tc.country, chef).Error)
			require.NoError(t, db.Exec("UPDATE orders SET currency=?, mode='test', subtotal=100, tax=10, tax_food=10, chef_tip=5, commission_rate=0.06 WHERE id=?", tc.currency, orderID).Error)
			stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{ID: "pi_allocation", Amount: 12000, Currency: tc.currency, Status: "requires_payment_method", ClientSecret: "fixture"}}
			response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regCreate(r, h) }, nil)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.Len(t, stub.created, 1)
			require.Equal(t, 12000, stub.created[0].Amount)
			require.Equal(t, 1100, stub.created[0].ApplicationFeeCents, "vendor gets 100 + 10 food GST + 5 tip - 6 commission = 109; platform holds remainder")
			require.Equal(t, "acct_vendor", stub.created[0].DestinationAccount)
		})
	}
}

func TestStripeRetryRepairsUnconfirmedDestinationSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, status, settlement string
		wantCode, updates        int
	}{
		{"unconfirmed", "requires_payment_method", "", 200, 1},
		{"awaiting confirmation", "requires_confirmation", "", 200, 1},
		{"already correct", "requires_payment_method", "acct_nz_vendor", 200, 0},
		{"wrong merchant", "requires_payment_method", "acct_other", 502, 0},
		{"processing", "processing", "", 200, 0},
		{"requires action", "requires_action", "", 200, 0},
		{"succeeded", "succeeded", "", 200, 0},
		{"canceled legacy", "canceled", "", 200, 0},
		{"canceled current", "canceled", "acct_nz_vendor", 409, 0},
		{"cancel failure", "requires_payment_method", "", 502, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupPayDB(t)
			customer := payUser(t, db, "customer")
			chef := payChef(t, db, payUser(t, db, "chef"))
			orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
			require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country='NZ', stripe_account_id='acct_nz_vendor', stripe_charges_enabled=1 WHERE id=?", chef).Error)
			require.NoError(t, db.Exec("UPDATE orders SET currency='NZD', mode='test', stripe_payment_intent_id='pi_saved', payment_provider='stripe' WHERE id=?", orderID).Error)
			stub := &stripeGatewayStub{replacement: &services.StripePaymentIntent{ID: "pi_replacement", Amount: 5000, Currency: "nzd", Status: "requires_payment_method", OnBehalfOf: "acct_nz_vendor", ClientSecret: "replacement"}, intent: &services.StripePaymentIntent{ID: "pi_saved", Amount: 5000, Currency: "nzd", Status: tc.status, OnBehalfOf: tc.settlement, ClientSecret: "fixture"}}
			if tc.name == "cancel failure" {
				stub.cancelErr = errors.New("stripe unavailable")
			}
			response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) { h.stripe = stub; regCreate(r, h) }, nil)
			require.Equal(t, tc.wantCode, response.Code, response.Body.String())
			require.Len(t, stub.settlements, tc.updates)
			if tc.updates > 0 {
				require.Equal(t, "pi_saved", stub.settlements[0])
			}
			if tc.wantCode == 200 && (tc.updates > 0 || tc.name == "canceled legacy") {
				require.Len(t, stub.created, 1)
				require.Equal(t, "fe3dr-order-"+orderID.String()+"-settlement-pi_saved", stub.created[0].IdempotencyKey)
				var updated models.Order
				require.NoError(t, db.First(&updated, "id = ?", orderID).Error)
				require.Equal(t, "pi_replacement", updated.StripePaymentIntentID)
			} else {
				require.Empty(t, stub.created)
			}
		})
	}
}

func TestStripeRefundWebhookLeavesPartialRefundUnmarked(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "completed", 50, "", "")
	require.NoError(t, db.Exec("UPDATE orders SET stripe_payment_intent_id = 'pi_part', refund_amount = 10 WHERE id = ?", orderID).Error)

	require.NoError(t, applyStripeRefund("pi_part", "re_1", "succeeded"))

	require.Equal(t, "re_1", orderColumn(t, db, orderID, "refund_id"))
	require.Empty(t, orderColumn(t, db, orderID, "refunded_at"))
}

func TestStripeCreateRefusesNewPaymentsWhenProviderIsOff(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.PaymentProviderState{}))
	require.NoError(t, services.DisablePaymentProvider(db, "AU", "stripe", time.Now()))
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	orderID := payOrder(t, db, customer, chef, "pending", 50, "", "")
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU', stripe_account_id = 'acct_vendor', stripe_charges_enabled = 1 WHERE id = ?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET currency = 'AUD', mode = 'test', commission_rate = 10 WHERE id = ?", orderID).Error)
	stub := &stripeGatewayStub{}

	response := callPay(customer, http.MethodPost, "/payments/order/"+orderID.String()+"/create", func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		regCreate(r, h)
	}, nil)

	require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
	require.Empty(t, stub.created)
}

func TestPayToHandoffOnlyResumesOwnersUnpaidIntent(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	other := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	order := payOrder(t, db, customer, chef, "pending", 50, "", "")
	setStripeIntent(t, db, order, "pi_original")
	require.NoError(t, db.Exec("UPDATE orders SET currency='AUD', mode='test' WHERE id=?", order).Error)
	require.NoError(t, db.Exec("UPDATE chef_profiles SET stripe_account_id='acct_vendor' WHERE id=?", chef).Error)
	pi := &services.StripePaymentIntent{ID: "pi_original", Amount: 5000, OnBehalfOf: "acct_vendor", Currency: "aud", ClientSecret: "fixture_secret", Status: "requires_payment_method", PaymentMethodTypes: []string{"card", "payto"}}
	stub := &stripeGatewayStub{intent: pi}
	register := func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		r.POST("/payments/order/:orderId/payto", h.ResumePayTo)
	}
	path := "/payments/order/" + order.String() + "/payto"
	require.Equal(t, 404, callPay(other, http.MethodPost, path, register, nil).Code)
	for range 2 {
		response := callPay(customer, http.MethodPost, path, register, nil)
		require.Equal(t, 200, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "fixture_secret")
		require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	}
	for _, status := range []string{"processing", "succeeded", "requires_action", "canceled"} {
		pi.Status = status
		response := callPay(customer, http.MethodPost, path, register, nil)
		require.Equal(t, 409, response.Code)
		require.NotContains(t, response.Body.String(), "fixture_secret")
	}
	pi.Status = "requires_payment_method"
	pi.Amount++
	require.Equal(t, 409, callPay(customer, http.MethodPost, path, register, nil).Code)
	pi.Amount--
	require.NoError(t, db.Exec("UPDATE orders SET status='cancelled' WHERE id=?", order).Error)
	require.Equal(t, 409, callPay(customer, http.MethodPost, path, register, nil).Code)
	require.Empty(t, stub.created)
	require.Empty(t, stub.settlements)
	require.Zero(t, countOutbox(t, db, "orders.paid"))
}

func TestPayToWebhookAndVerifyShareOneCapture(t *testing.T) {
	db := setupPayDB(t)
	customer := payUser(t, db, "customer")
	chef := payChef(t, db, payUser(t, db, "chef"))
	order := payOrder(t, db, customer, chef, "pending", 35, "", "")
	setStripeIntent(t, db, order, "pi_payto")
	require.NoError(t, db.Exec("UPDATE orders SET currency='AUD', mode='test' WHERE id=?", order).Error)
	pi := &services.StripePaymentIntent{ID: "pi_payto", Amount: 3500, AmountReceived: 3500, Currency: "aud", Status: "succeeded", PaymentMethodTypes: []string{"card", "payto"}, Method: "payto"}
	stub := &stripeGatewayStub{intent: pi}
	event, err := json.Marshal(pi)
	require.NoError(t, err)
	h := &PaymentHandler{stripe: stub}
	for range 2 {
		require.NoError(t, h.handleStripePaymentSucceeded(t.Context(), event))
	}
	response := callPay(customer, http.MethodPost, "/payments/order/"+order.String()+"/verify", func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		regVerify(r, h)
	}, map[string]string{"stripePaymentIntentId": pi.ID})
	require.Equal(t, 200, response.Code, response.Body.String())
	require.Equal(t, "payto", orderColumn(t, db, order, "payment_method"))
	require.EqualValues(t, 1, countOutbox(t, db, services.SubjectChefNewOrder))
	require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
	var payload string
	require.NoError(t, db.Raw("SELECT payload FROM outbox_events WHERE subject='orders.paid'").Scan(&payload).Error)
	require.Contains(t, payload, `"amountMinor":3500`)
	require.Contains(t, payload, `"method":"payto"`)
	require.NotContains(t, payload, "client_secret")
}

func TestReaderCannotTakeOverOnlineOrForeignCheckout(t *testing.T) {
	db := setupPayDB(t)
	owner := payUser(t, db, "chef")
	chef := payChef(t, db, owner)
	buyer := payUser(t, db, "customer")
	id := payOrderOn(t, db, "stripe", buyer, chef, "pending", 35, "", "")
	number := orderColumn(t, db, id, "order_number")
	register := func(r *gin.Engine, h *PaymentHandler) {
		r.POST("/reader", h.CollectOnReader)
	}
	for _, user := range []uuid.UUID{buyer, owner} {
		res := callPay(user, http.MethodPost, "/reader", register, map[string]string{"orderNumber": number})
		require.Equal(t, 404, res.Code)
	}
	require.Empty(t, orderColumn(t, db, id, "stripe_payment_intent_id"))
	require.Zero(t, countOutbox(t, db, "orders.paid"))
}

type kitchenReaderStub struct {
	stripeGatewayStub
	readers []string
}

func (s *kitchenReaderStub) SendToReader(_ context.Context, reader, intent string) error {
	s.readers = append(s.readers, reader+"/"+intent)
	return nil
}

func TestKitchenReaderChargesOnceAndRechecksBeforeFulfilment(t *testing.T) {
	db := setupPayDB(t)
	owner := payUser(t, db, "chef")
	chef := payChef(t, db, owner)
	buyer := payUser(t, db, "customer")
	id := payOrderOn(t, db, "stripe", buyer, chef, "pending", 35, "", "")
	require.NoError(t, db.Exec("ALTER TABLE orders ADD COLUMN fulfillment_type TEXT DEFAULT 'pickup'").Error)
	require.NoError(t, db.Exec("UPDATE chef_profiles SET mode='test', payout_country='AU', stripe_account_id='acct_au', stripe_charges_enabled=1 WHERE id=?", chef).Error)
	require.NoError(t, db.Exec("UPDATE orders SET mode='test', currency='AUD', payment_method='stripe_reader', commission_rate=10 WHERE id=?", id).Error)
	require.NoError(t, db.Exec("INSERT INTO platform_settings(key,value) VALUES (?,?)", "stripe.AU.reader.test."+chef.String(), "tmr_kitchen").Error)
	stub := &kitchenReaderStub{}
	stub.intent = &services.StripePaymentIntent{ID: "pi_reader", OnBehalfOf: "acct_au", Amount: 3500, Currency: "aud", Status: "requires_payment_method", PaymentMethodTypes: []string{"card_present"}, ClientSecret: "do_not_expose"}
	register := func(r *gin.Engine, h *PaymentHandler) {
		h.stripe = stub
		r.POST("/reader", h.CollectOnReader)
	}
	body := map[string]any{"orderNumber": orderColumn(t, db, id, "order_number"), "readerId": "tmr_other", "amount": 1}
	require.Equal(t, 404, callPay(buyer, http.MethodPost, "/reader", register, body).Code)
	res := callPay(owner, http.MethodPost, "/reader", register, body)
	require.Equal(t, 202, res.Code, res.Body.String())
	require.NotContains(t, res.Body.String(), "do_not_expose")
	require.Len(t, stub.created, 1)
	require.True(t, stub.created[0].CardPresent)
	require.Equal(t, 3500, stub.created[0].Amount)
	body["checkOnly"] = true
	require.Equal(t, 202, callPay(owner, http.MethodPost, "/reader", register, body).Code)
	require.Equal(t, []string{"tmr_kitchen/pi_reader"}, stub.readers)
	require.Zero(t, countOutbox(t, db, "orders.paid"))
	stub.intent.Status, stub.intent.Method, stub.intent.AmountReceived = "succeeded", "card_present", 3500
	for range 2 {
		res = callPay(owner, http.MethodPost, "/reader", register, body)
		require.Equal(t, 200, res.Code, res.Body.String())
	}
	require.Len(t, stub.created, 1)
	require.EqualValues(t, 1, countOutbox(t, db, "orders.paid"))
	require.EqualValues(t, 1, countOutbox(t, db, services.SubjectChefNewOrder))
}
