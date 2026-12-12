package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/homechef/api/services"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func regionalDriverDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("owned disposable PostgreSQL fixture required")
	}
	require.Contains(t, dsn, "127.0.0.1:5432/homechef_regional_test")
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	previous := database.DB
	previousConfig := config.AppConfig
	database.DB = db
	config.AppConfig = &config.Config{Environment: "test"}
	t.Cleanup(func() {
		database.DB = previous
		config.AppConfig = previousConfig
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, database.Migrate())
	return db
}

func regionalDriverUser(t *testing.T, db *gorm.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, db.Exec("INSERT INTO users (id,email,first_name,last_name,role,auth_pool) VALUES (?,?, 'Regional','Driver','delivery','business')", id, id.String()+"@example.test").Error)
	t.Cleanup(func() {
		require.NoError(t, db.Exec("DELETE FROM delivery_partners WHERE user_id=?", id).Error)
		require.NoError(t, db.Exec("DELETE FROM users WHERE id=?", id).Error)
	})
	return id
}

func postDriverPersonal(t *testing.T, id uuid.UUID, country, state, phone string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]any{"country": country, "state": state, "city": "Test City", "emergencyContact": "Test Contact", "emergencyPhone": phone, "vehicleType": "bike"})
	require.NoError(t, err)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", id); c.Next() })
	r.POST("/driver/onboarding/personal", NewDriverOnboardingHandler().DriverOnboardingPersonal)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/driver/onboarding/personal", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestRegionalDriverOnboardingPersistsMarket(t *testing.T) {
	db := regionalDriverDB(t)
	for _, tc := range []struct{ country, state, phone, zone, provider string }{
		{"AU", "WA", "412345678", "Australia/Perth", "stripe"},
		{"NZ", "CIT", "211234567", "Pacific/Chatham", "stripe"},
		{"IN", "OD", "9876543210", "Asia/Kolkata", "cashfree"},
	} {
		t.Run(tc.country, func(t *testing.T) {
			user := regionalDriverUser(t, db)
			w := postDriverPersonal(t, user, tc.country, tc.state, tc.phone)
			require.Equal(t, 200, w.Code, w.Body.String())
			var partner models.DeliveryPartner
			require.NoError(t, db.Where("user_id=?", user).First(&partner).Error)
			require.Equal(t, tc.country, partner.PayoutCountry)
			require.Equal(t, tc.zone, partner.Timezone)
			require.Equal(t, tc.provider, partner.PaymentProvider)
			if tc.country != "IN" {
				response := postDriverPayout(t, user, map[string]any{"payoutMethod": "bank_transfer", "bankAccountNumber": "12345678", "bankIFSC": "HDFC0001234", "bankAccountName": "Test"})
				require.Equal(t, 422, response.Code, response.Body.String())
				require.Contains(t, response.Body.String(), "market_provider_mismatch")
			}
		})
	}
}

func TestRegionalDriverRejectsInvalidMarketsAndPhones(t *testing.T) {
	db := regionalDriverDB(t)
	for _, tc := range []struct{ country, state, phone string }{{"US", "CA", "412345678"}, {"AU", "WA", "9876543210"}, {"NZ", "AUK", "123"}} {
		id := regionalDriverUser(t, db)
		w := postDriverPersonal(t, id, tc.country, tc.state, tc.phone)
		require.Equal(t, 400, w.Code, w.Body.String())
		var n int64
		require.NoError(t, db.Model(&models.DeliveryPartner{}).Where("user_id=?", id).Count(&n).Error)
		require.Zero(t, n)
	}
}

func TestRegionalDriverCannotChangeConnectedCountry(t *testing.T) {
	db := regionalDriverDB(t)
	id := regionalDriverUser(t, db)
	require.Equal(t, 200, postDriverPersonal(t, id, "AU", "WA", "412345678").Code)
	require.NoError(t, db.Model(&models.DeliveryPartner{}).Where("user_id=?", id).Update("stripe_account_id", "acct_fixture").Error)
	w := postDriverPersonal(t, id, "NZ", "AUK", "211234567")
	require.Equal(t, 409, w.Code, w.Body.String())
	require.True(t, strings.Contains(w.Body.String(), "country"))
}

func TestRegionalDriverPayoutWaitsForConfiguration(t *testing.T) {
	db := regionalDriverDB(t)
	id := regionalDriverUser(t, db)
	require.Equal(t, 200, postDriverPersonal(t, id, "NZ", "AUK", "211234567").Code)
	response := postDriverPayout(t, id, map[string]any{"payoutMethod": "stripe"})
	require.Equal(t, 503, response.Code, response.Body.String())
	var partner models.DeliveryPartner
	require.NoError(t, db.Where("user_id=?", id).First(&partner).Error)
	require.Equal(t, 1, partner.OnboardingStep)
	require.Empty(t, partner.PayoutMethod)
}

func TestRegionalDriverCannotAcceptForeignMarketOrder(t *testing.T) {
	db := regionalDriverDB(t)
	driver := regionalDriverUser(t, db)
	require.Equal(t, 200, postDriverPersonal(t, driver, "AU", "WA", "412345678").Code)
	require.NoError(t, db.Model(&models.DeliveryPartner{}).Where("user_id=?", driver).Updates(map[string]any{"is_verified": true, "is_online": true}).Error)
	kitchen := uuid.New()
	order := uuid.New()
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name,payout_country) VALUES (?,?,?,'NZ')", kitchen, driver, kitchen.String()).Error)
	require.NoError(t, db.Exec("INSERT INTO orders(id,order_number,customer_id,chef_id,subtotal,total,currency,status) VALUES (?,?,?,?,10,10,'NZD','ready')", order, order.String(), driver, kitchen).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Exec("DELETE FROM orders WHERE id=?", order).Error)
		require.NoError(t, db.Exec("DELETE FROM chef_profiles WHERE id=?", kitchen).Error)
	})
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", driver) })
	r.POST("/delivery/:id/accept", (&DeliveryHandler{}).AcceptDelivery)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/delivery/"+order.String()+"/accept", nil))
	require.Equal(t, 422, w.Code, w.Body.String())
	var saved models.Order
	require.NoError(t, db.First(&saved, "id=?", order).Error)
	require.Nil(t, saved.DeliveryID)
}

func TestRegionalDriverEarningsUseLocalDatesAndOneCurrency(t *testing.T) {
	db := regionalDriverDB(t)
	user := regionalDriverUser(t, db)
	require.Equal(t, 200, postDriverPersonal(t, user, "NZ", "CIT", "211234567").Code)
	var partner models.DeliveryPartner
	require.NoError(t, db.Where("user_id=?", user).First(&partner).Error)
	chef := uuid.New()
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name,payout_country) VALUES (?,?,?,'NZ')", chef, user, chef.String()).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DELETE FROM chef_profiles WHERE id=?", chef).Error) })
	for _, currency := range []string{"NZD", "AUD"} {
		order, delivery := uuid.New(), uuid.New()
		require.NoError(t, db.Exec("INSERT INTO orders(id,order_number,customer_id,chef_id,subtotal,total,currency) VALUES (?,?,?,?,12,12,?)", order, order.String(), user, chef, currency).Error)
		require.NoError(t, db.Exec("INSERT INTO deliveries(id,order_id,delivery_partner_id,status,total_payout,tip,delivery_fee,delivered_at) VALUES (?,?,?,'delivered',12,2,10,'2026-11-30T11:00:00Z')", delivery, order, partner.ID).Error)
		t.Cleanup(func() {
			require.NoError(t, db.Exec("DELETE FROM deliveries WHERE id=?", delivery).Error)
			require.NoError(t, db.Exec("DELETE FROM orders WHERE id=?", order).Error)
		})
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", user) })
	r.GET("/earnings", (&DeliveryHandler{}).GetEarnings)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/earnings?period=all", nil))
	require.Equal(t, 200, w.Code, w.Body.String())
	var response struct {
		Currency      string
		Timezone      string
		TotalEarnings float64
		Daily         []struct {
			Date     string
			Earnings float64
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Equal(t, "NZD", response.Currency)
	require.Equal(t, "Pacific/Chatham", response.Timezone)
	require.Equal(t, 12.0, response.TotalEarnings)
	require.Len(t, response.Daily, 1)
	require.Equal(t, "2026-12-01", response.Daily[0].Date)
}

type regionalStripeTransport func(*http.Request) (*http.Response, error)

func (f regionalStripeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRegionalDriverStripeConnectContractAndReadiness(t *testing.T) {
	db := regionalDriverDB(t)
	previousTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previousTransport; services.InvalidateStripe() })
	config.AppConfig.StripeSecretKey = "sk_test_contract_fixture"
	config.AppConfig.StripePublishableKey = "pk_test_contract_fixture"
	config.AppConfig.StripeMarkets = map[string]config.StripeMarketSlots{}
	for _, country := range []string{"AU", "NZ"} {
		config.AppConfig.StripeMarkets[country] = config.StripeMarketSlots{Live: config.StripeCredentials{SecretKey: "sk_test_contract_fixture", PublishableKey: "pk_test_contract_fixture"}}
	}
	for _, country := range []string{"AU", "NZ"} {
		t.Run(country, func(t *testing.T) {
			services.InvalidateStripe()
			user := regionalDriverUser(t, db)
			state, phone := "WA", "412345678"
			if country == "NZ" {
				state, phone = "CIT", "211234567"
			}
			require.Equal(t, 200, postDriverPersonal(t, user, country, state, phone).Code)
			accounts := 0
			accountID := "acct_" + country + "_fixture"
			http.DefaultTransport = regionalStripeTransport(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "api.stripe.com", r.URL.Host)
				require.NoError(t, r.ParseForm())
				body := ""
				switch r.URL.Path {
				case "/v1/accounts":
					accounts++
					require.Equal(t, country, r.Form.Get("country"))
					require.NotEmpty(t, r.Header.Get("Idempotency-Key"))
					require.Equal(t, "express", r.Form.Get("type"))
					body = fmt.Sprintf(`{"id":%q,"country":%q}`, accountID, country)
				case "/v1/account_links":
					require.Equal(t, accountID, r.Form.Get("account"))
					body = `{"url":"https://connect.stripe.com/setup/fixture","expires_at":1900000000}`
				case "/v1/accounts/" + accountID:
					body = fmt.Sprintf(`{"id":%q,"country":%q,"details_submitted":true,"payouts_enabled":true,"charges_enabled":true}`, accountID, country)
				default:
					t.Fatalf("unexpected Stripe request: %s", r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("userID", user) })
			r.POST("/connect", NewStripeConnectHandler().CreateDriverStripeAccount)
			for i := 0; i < 2; i++ {
				w := httptest.NewRecorder()
				req := httptest.NewRequest("POST", "/connect", strings.NewReader(`{}`))
				req.Header.Set("Content-Type", "application/json")
				r.ServeHTTP(w, req)
				require.Equal(t, 200, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), "https://connect.stripe.com/setup/fixture")
			}
			require.Equal(t, 1, accounts)
			response := postDriverPayout(t, user, map[string]any{"payoutMethod": "stripe"})
			require.Equal(t, 200, response.Code, response.Body.String())
			var partner models.DeliveryPartner
			require.NoError(t, db.Where("user_id=?", user).First(&partner).Error)
			require.Equal(t, accountID, partner.StripeAccountID)
			require.Equal(t, "stripe", partner.PayoutMethod)
			require.Equal(t, 4, partner.OnboardingStep)
			require.True(t, partner.StripePayoutsEnabled)
		})
	}
}

func TestRegionalCapacityPreservesSQLCalendarDate(t *testing.T) {
	db := regionalDriverDB(t)
	user := regionalDriverUser(t, db)
	chef, item := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name) VALUES (?,?,?)", chef, user, chef.String()).Error)
	require.NoError(t, db.Exec("INSERT INTO menu_items(id,chef_id,name,price) VALUES (?,?,'Regional fixture',10)", item, chef).Error)
	t.Cleanup(func() {
		require.NoError(t, db.Exec("DELETE FROM menu_item_daily_sales WHERE menu_item_id=?", item).Error)
		require.NoError(t, db.Exec("DELETE FROM chef_slot_daily_bookings WHERE chef_id=?", chef).Error)
		require.NoError(t, db.Exec("DELETE FROM menu_items WHERE id=?", item).Error)
		require.NoError(t, db.Exec("DELETE FROM chef_profiles WHERE id=?", chef).Error)
	})
	for i, zone := range []string{"Australia/Perth", "Pacific/Chatham"} {
		loc, err := time.LoadLocation(zone)
		require.NoError(t, err)
		created := time.Date(2026, time.December, 10+i, 0, 10, 0, 0, loc)
		order := models.Order{CreatedAt: created, Timezone: zone}
		day := services.CapacityDay(created, loc)
		require.NoError(t, services.ReserveCapacity(db, chef, item, 1, 1, day))
		require.ErrorIs(t, services.ReserveCapacity(db, chef, item, 1, 1, day), services.ErrSoldOut)
		require.NoError(t, services.ReserveSlot(db, chef, "lunch", 1, 1, day))
		var actual string
		require.NoError(t, db.Raw("SELECT sale_date::text FROM menu_item_daily_sales WHERE menu_item_id=? AND sale_date=?", item, day).Scan(&actual).Error)
		require.Equal(t, created.Format("2006-01-02"), actual)
		releaseDay := services.CapacityDay(order.CreatedAt, services.OrderLocation(&order))
		require.NoError(t, services.ReleaseCapacity(db, item, 1, releaseDay))
		require.NoError(t, services.ReleaseSlot(db, chef, "lunch", 1, releaseDay))
		var sold, booked int
		require.NoError(t, db.Raw("SELECT sold_qty FROM menu_item_daily_sales WHERE menu_item_id=? AND sale_date=?", item, day).Scan(&sold).Error)
		require.NoError(t, db.Raw("SELECT booked_qty FROM chef_slot_daily_bookings WHERE chef_id=? AND booking_date=?", chef, day).Scan(&booked).Error)
		require.Zero(t, sold)
		require.Zero(t, booked)
	}
}
