package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func checkDirectPayment(t *testing.T, db *gorm.DB, order *models.Order, country string) {
	t.Helper()
	standalone := order.Mode == "live"
	sdk := "acct_fixture"
	if standalone {
		sdk = ""
		require.Equal(t, "merchant:acct_fixture", order.StripeDirectAccount)
	} else {
		require.Equal(t, sdk, order.StripeDirectAccount)
	}
	require.Zero(t, order.CommissionRate)
	require.Zero(t, order.PlatformFee)
	require.Equal(t, services.ToMinor(order.Total, order.Currency), 1000)
	currency := strings.ToLower(order.Currency)
	ownerSetup := standalone && !services.KitchenBound(order.ChefID)
	intent := "pi_direct_" + country + order.Mode
	token, signing := "rk_live_fixture", "whsec_direct"
	var canonical string
	if ownerSetup {
		token, signing = "rk_live_" + strings.Repeat("x", 32), "whsec_" + strings.Repeat("x", 32)
		intent += "_owner"
	}
	paid := fmt.Sprintf(`{"id":%q,"amount":1000,"amount_received":1000,"currency":%q,"status":"succeeded","payment_method":{"type":"card"}}`,intent,currency)
	created := 0
	captured := false
	http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response,error) {
		require.Equal(t,"api.stripe.com",r.Host)
		body := fmt.Sprintf(`{"id":%q,"amount":1000,"currency":%q,"status":"requires_payment_method","client_secret":"fixture"}`,intent,currency)
		if standalone {
			require.Empty(t, r.Header.Get("Stripe-Account"))
			require.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
		}
		if ownerSetup && r.URL.Path == "/v1/events/evt_fixture" {
			return &http.Response{StatusCode:200, Body:io.NopCloser(strings.NewReader(canonical))},nil
		}
		if standalone && r.URL.Path == "/v1/account" {
			body = merchantFixture(country)
		} else if r.URL.Path == "/v1/accounts/acct_fixture" {
			require.Empty(t,r.Header.Get("Stripe-Account"))
			body = directAccountFixture(country)
		} else {
			require.Equal(t,sdk,r.Header.Get("Stripe-Account"))
			switch r.URL.Path {
			case "/v1/payment_intents":
				created++
				require.NoError(t,r.ParseForm())
				require.Equal(t,"1000",r.Form.Get("amount"))
				require.Equal(t,currency,r.Form.Get("currency"))
				require.NotEmpty(t,r.Header.Get("Idempotency-Key"))
				for _, k := range []string{"application_fee_amount","on_behalf_of","transfer_data[destination]"} {
					require.False(t,r.Form.Has(k))
				}
			case "/v1/payment_intents/"+intent:
				if captured { body = paid }
			default:
				t.Fatalf("unexpected Stripe call %s",r.URL.Path)
			}
		}
		if standalone {
			body = strings.Replace(body, "{", `{"livemode":true,`, 1)
		}
		return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(body))},nil
	})
	endpoint := "/payments/order/"+order.ID.String()
	for range 2 {
		w := callPay(order.CustomerID,"POST",endpoint+"/create",regCreate,nil)
		require.Equal(t,200,w.Code,w.Body.String())
		require.Contains(t,w.Body.String(),`"stripeAccountId":"`+sdk+`"`)
	}
	require.Equal(t,1,created)
	require.False(t,services.IsChefTransferDeferred(db,order.ID))
	captured = true
	t.Setenv("STRIPE_"+country+"_TEST_DIRECT_CHARGES","false")
	t.Setenv("STRIPE_"+country+"_TEST_CONNECT_WEBHOOK_SECRET","whsec_direct")
	r := gin.New()
	r.POST("/hook",NewPaymentHandler().StripeWebhook)
	send := func(account, payload string, want int) {
		body := fmt.Sprintf(`{"account":%q,"id":"evt_fixture","type":"payment_intent.succeeded","livemode":false,"data":{"object":%s}}`,account,payload)
		path := "/hook?market="+country+"&mode=test&connect=1"
		if standalone {
			path = "/hook?market="+country+"&mode=live&merchant=1"
			body = fmt.Sprintf(`{"id":"evt_fixture","type":"payment_intent.succeeded","livemode":true,"data":{"object":%s}}`, strings.Replace(payload, "{", `{"livemode":true,`, 1))
			if account != "acct_fixture" {
				body = strings.Replace(body, intent, "pi_other", 1)
			}
		}
		if ownerSetup {
			path += "&kitchen=" + order.ChefID.String()
			canonical = body
			if account == "acct_other" {
				body = strings.Replace(body, "pi_other", intent, 1)
			}
		}
		req := httptest.NewRequest("POST",path,strings.NewReader(body))
		ts := time.Now().Unix()
		mac := hmac.New(sha256.New,[]byte(signing))
		fmt.Fprintf(mac,"%d.%s",ts,body)
		req.Header.Set("Stripe-Signature",fmt.Sprintf("t=%d,v1=%x",ts,mac.Sum(nil)))
		w := httptest.NewRecorder()
		r.ServeHTTP(w,req)
		require.Equal(t,want,w.Code,w.Body.String())
	}
	otherCurrency := "nzd"
	if country == "NZ" {
		otherCurrency = "aud"
	}
	foreignStatus := 200
	if standalone {
		foreignStatus = 422
	}
	send("acct_fixture", strings.Replace(paid, currency, otherCurrency, 1), foreignStatus)
	send("acct_other", paid, 200)
	require.NoError(t,db.First(order,order.ID).Error)
	require.Equal(t,models.PaymentPending,order.PaymentStatus)
	send("acct_fixture", paid, 200)
	send("acct_fixture", paid, 200)
	w := callPay(order.CustomerID,"POST",endpoint+"/verify",regVerify,map[string]string{"stripePaymentIntentId":intent})
	require.Equal(t,200,w.Code,w.Body.String())
	require.NoError(t,db.First(order,order.ID).Error)
	require.Equal(t,models.PaymentCompleted,order.PaymentStatus)
	var count int64
	require.NoError(t,db.Model(&models.OutboxEvent{}).Where("aggregate_id=? AND subject=?",order.ID.String(),services.SubjectChefNewOrder).Count(&count).Error)
	require.EqualValues(t,1,count)
}

func directAccountFixture(country string) string {
	return fmt.Sprintf(`{"id":"acct_fixture","country":%q,"charges_enabled":true,"payouts_enabled":true,"controller":{"fees":{"payer":"account"},"losses":{"payments":"stripe"},"stripe_dashboard":{"type":"full"}}}`,country)
}

func prepareDirectCheckout(t *testing.T, country string) {
	t.Helper()
	config.AppConfig.StripeWeeklyPayouts = true
	config.AppConfig.StripeMarkets = map[string]config.StripeMarketSlots{
		country: {Test: config.StripeCredentials{SecretKey:"sk_test_fixture", PublishableKey:"pk_test_fixture"}},
	}
	services.InvalidateStripe()
	original := http.DefaultTransport
	t.Cleanup(func(){ http.DefaultTransport = original; services.InvalidateStripe() })
	http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://api.stripe.com/v1/accounts/acct_fixture", r.URL.String())
		require.Empty(t, r.Header.Get("Stripe-Account"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(directAccountFixture(country)))}, nil
	})
}
