package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
	"github.com/lib/pq"
)

func TestWeeklyMenuDates(t *testing.T) {
	require.False(t, validMenuDates([]string{"2026-02-29"}))
	require.False(t, validMenuDates([]string{"2026-12-30", "2026-12-30"}))
	require.True(t, validMenuDates([]string{"2026-12-30"}))
	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	dish := models.MenuItem{}
	require.True(t, dish.OfferedOn(day))
	dish.AvailableDays = pq.Int64Array{4}
	require.False(t, dish.OfferedOn(day))
	dish.AvailableDates = pq.StringArray{"2026-12-30"}
	require.True(t, dish.OfferedOn(day))
	require.False(t, dish.OfferedOn(day.AddDate(0, 0, 1)))
}

func TestRegionalWeeklyMenu(t *testing.T) {
	t.Run("ordinary reservation", func(t *testing.T) { regionalWeeklyOrder(t, false, "") })
	t.Run("test merchant payment", func(t *testing.T) { regionalWeeklyOrder(t, true, "") })
	for _, market := range []string{"AU", "NZ"} {
		t.Run("owner setup "+market, func(t *testing.T) { regionalWeeklyOrder(t, false, "owner-"+market) })
		t.Run("standalone "+market, func(t *testing.T) { regionalWeeklyOrder(t, false, market) })
		t.Run("direct "+market, func(t *testing.T) { regionalWeeklyOrder(t, true, market) })
	}
}

func regionalWeeklyOrder(t *testing.T, testPayment bool, direct string) {
	ownerSetup := len(direct) == 8 && direct[:6] == "owner-"
	if ownerSetup { direct = direct[6:] }
	country := "AU"
	standalone := direct != "" && !testPayment
	if direct != "" {
		country = direct
	}
	if testPayment && direct != "" {
		t.Setenv("STRIPE_"+direct+"_TEST_DIRECT_CHARGES", "true")
		t.Setenv("STRIPE_"+direct+"_TEST_CONNECT_WEBHOOK_SECRET", "whsec_direct")
	}
	db := regionalDriverDB(t)
	if direct != "" {
		bps, err := directMenuRate(db)
		require.NoError(t, err)
		require.Equal(t, 399.0, bps)
	}
	user := regionalDriverUser(t, db)
	chef := uuid.New()
	loc, err := time.LoadLocation("Australia/Melbourne")
	require.NoError(t, err)
	day := services.CapacityDay(time.Now(), loc).AddDate(0, 0, 9)
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name,is_active,is_verified,timezone) VALUES (?,?,?,true,true,?)", chef, user, chef.String(), loc.String()).Error)
	t.Cleanup(func() {
		db.Exec("DELETE FROM menu_items WHERE chef_id=?", chef)
		db.Exec("DELETE FROM chef_profiles WHERE id=?", chef)
	})
	for i, name := range []string{"Thali", "Curry", "Pending"} {
		require.NoError(t, db.Exec("INSERT INTO menu_items(id,chef_id,name,price,is_available,is_approved,available_dates) VALUES (?,?,?,10,true,?,?)", uuid.New(), chef, name, i != 2, pq.StringArray{day.AddDate(0, 0, i).Format(time.DateOnly)}).Error)
	}
	router := gin.New()
	router.GET("/chefs/:id/menu", (&ChefHandler{}).GetChefMenu)
	for _, offset := range []int{0, 1, 6} {
		date := day.AddDate(0, 0, offset).Format(time.DateOnly)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/chefs/"+chef.String()+"/menu?date="+date, nil))
		if offset == 6 {
			require.Equal(t, 400, w.Code)
			continue
		}
		require.Equal(t, 200, w.Code, w.Body.String())
		var body struct {
			Items []models.MenuItemResponse
			ServiceDate string
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Equal(t, date, body.ServiceDate)
		require.Len(t, body.Items, 2)
		for _, item := range body.Items {
			require.NotEqual(t, "Pending", item.Name)
			require.Equal(t, item.AvailableDates[0] == date, item.IsAvailable)
		}
	}

	// A closed kitchen can take a future reservation, but must reject that
	// same dish on another date and must reserve only the selected day.
	customer := regionalDriverUser(t, db)
	if testPayment {
		require.NoError(t, db.Exec("UPDATE chef_profiles SET mode='test',payment_provider='stripe',stripe_account_id='',stripe_charges_enabled=false WHERE id=?", chef).Error)
		now := time.Now()
		practice := models.StripeSandbox{ChefID: chef, Country: "AU", AccountID: "acct_fixture", IntentID: "pi_practice", PaidAt: &now}
		if direct != "" {
			prepareDirectCheckout(t, country)
			practice.Country = country
			receipt := models.StripeDirectSandbox(practice)
			require.NoError(t, db.Create(&receipt).Error)
			t.Cleanup(func() { db.Delete(&receipt) })
		} else {
			require.NoError(t, db.Create(&practice).Error)
			t.Cleanup(func() { db.Delete(&practice) })
		}
		require.NoError(t, db.Exec("UPDATE menu_items SET mode='test' WHERE chef_id=?", chef).Error)
	}
	require.NoError(t, db.Exec("UPDATE chef_profiles SET offers_pickup=true, accepting_orders=false, stripe_payouts_enabled=true, payout_country=? WHERE id=?", country, chef).Error)
	if standalone {
		prepareKitchenMerchant(t, db, chef, user, country, ownerSetup)
	}
	settings := models.ChefCapacitySettings{ChefID: chef, SlotsEnabled: true, CutoffEnabled: true,
		DinnerSlotStart: "20:00", DinnerSlotEnd: "21:00", DinnerCutoff: "00:00"}
	require.NoError(t, db.Create(&settings).Error)
	t.Cleanup(func() {
		db.Exec("DELETE FROM outbox_events WHERE aggregate_id=?", customer.String())
		db.Exec("DELETE FROM outbox_events WHERE aggregate_id IN (SELECT id::text FROM orders WHERE chef_id=?)", chef)
		db.Exec("DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE chef_id=?)", chef)
		db.Exec("DELETE FROM orders WHERE chef_id=?", chef)
		db.Exec("DELETE FROM menu_item_daily_sales WHERE chef_id=?", chef)
		db.Delete(&settings)
	})
	var dish models.MenuItem
	require.NoError(t, db.Where("chef_id=? AND name='Thali'", chef).First(&dish).Error)
	require.NoError(t, db.Model(&dish).Update("daily_capacity", 1).Error)
	router.POST("/orders", func(c *gin.Context) {
		c.Set("userID", customer)
		c.Set("userEmail", services.DefaultTestModePolicy().ViewerEmails[0])
		(&OrderHandler{}).CreateOrder(c)
	})
	place := func(date string, want int) {
		payload, err := json.Marshal(CreateOrderRequest{ChefID: chef, DeliveryDate: date, DeliverySlot: "dinner", FulfillmentType: "pickup",
			Items: []CreateOrderItem{{MenuItemID: dish.ID, Quantity: 1}}})
		require.NoError(t, err)
		req := httptest.NewRequest("POST", "/orders", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
	}
	place(time.Now().In(loc).Format(time.DateOnly), 409)
	place(day.AddDate(0, 0, 1).Format(time.DateOnly), 400)
	place(day.Format(time.DateOnly), 201)
	place(day.Format(time.DateOnly), 409)
	var order models.Order
	require.NoError(t, db.Where("chef_id=?", chef).First(&order).Error)
	require.Equal(t, day.Format(time.DateOnly), services.ReservedDay(&order).Format(time.DateOnly))
	require.Equal(t, services.CurrencyForCountry(country), strings.ToLower(order.Currency))
	require.Equal(t, 20, order.ScheduledFor.In(loc).Hour())
	if direct != "" {
		var stored models.MenuItem
		require.NoError(t, db.First(&stored, dish.ID).Error)
		require.Equal(t, 10.0, stored.Price)
		var line models.OrderItem
		require.NoError(t, db.Where("order_id = ?", order.ID).First(&line).Error)
		require.Equal(t, 10.40, line.Price)
		require.Equal(t, 10.40, order.Subtotal)
		checkDirectPayment(t, db, &order, country)
	} else if testPayment {
		require.Equal(t, models.ChefModeTest, order.Mode)
		amount := services.ToMinor(order.Total, order.Currency)
		stub := &stripeGatewayStub{intent: &services.StripePaymentIntent{
			ID: "pi_weekly_fixture", OnBehalfOf: "acct_fixture", Amount: amount,
			Currency: "aud", Status: "requires_payment_method", ClientSecret: "fixture",
		}}
		endpoint := "/payments/order/" + order.ID.String()
		created := callPay(customer, "POST", endpoint+"/create", func(r *gin.Engine, h *PaymentHandler) {
			h.stripe = stub
			regCreate(r, h)
		}, nil)
		require.Equal(t, 200, created.Code)
		require.Len(t, stub.created, 1)
		require.Equal(t, amount, stub.created[0].Amount)
		require.Equal(t, "acct_fixture", stub.created[0].DestinationAccount)
		require.Equal(t, order.ID.String(), stub.created[0].Metadata["order_id"])
		verify := func(want int) {
			w := callPay(customer, "POST", endpoint+"/verify", func(r *gin.Engine, h *PaymentHandler) {
				h.stripe = stub
				regVerify(r, h)
			}, map[string]string{"stripePaymentIntentId": stub.intent.ID})
			require.Equal(t, want, w.Code, w.Body.String())
		}
		verify(400)
		stub.intent.Status = "succeeded"
		stub.intent.AmountReceived = amount
		verify(200)
		verify(200)
		require.NoError(t, db.First(&order, order.ID).Error)
		require.Equal(t, models.PaymentCompleted, order.PaymentStatus)
		for subject, aggregate := range map[string]uuid.UUID{services.SubjectChefNewOrder: order.ID, "orders.paid": customer} {
			var count int64
			require.NoError(t, db.Model(&models.OutboxEvent{}).Where("aggregate_id=? AND subject=?", aggregate.String(), subject).Count(&count).Error)
			require.EqualValues(t, 1, count)
		}
	}
	if testPayment || standalone {
		checkWeeklyStripeCancellation(t, db, order)
	} else {
		require.NoError(t, services.ReleaseOrderCapacity(db, &order))
	}
	limit := 1
	_, sold := services.RemainingToday(dish.ID, &limit, day)
	require.False(t, sold)
}
