package services

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAnalyticsEvent(t *testing.T) {
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	order := `{"order_id":"o1","order_number":"HC-1","customer_id":"c1","chef_id":"k1","status":"%s","total":420.5,"currency":"INR","fulfillment_type":"pickup","reason":"free text"}`
	payment := `{"type":"x","user_id":"c1","data":{"orderId":"o1","orderNumber":"HC-1","amount":300,"orderTotal":420.5,"method":"card","currency":"AUD"}}`
	cases := []struct{ subject, payload, event string }{
		{SubjectOrderCreated, strings.Replace(order, "%s", "pending", 1), "order_created"},
		{SubjectOrderUpdated, strings.Replace(order, "%s", "accepted", 1), "order_status_changed"},
		{SubjectOrderDelivered, strings.Replace(order, "%s", "delivered", 1), "order_delivered"},
		{SubjectOrderCancelled, strings.Replace(order, "%s", "cancelled", 1), "order_cancelled"},
		{SubjectPaymentSuccess, payment, "payment_succeeded"},
		{SubjectPaymentFailed, payment, "payment_failed"},
	}
	for _, c := range cases {
		got, ok := analyticsEvent(c.subject, []byte(c.payload), "msg-1", at, "production")
		if !ok || got.Event != c.event || got.DistinctID != "c1" || got.Properties["order_id"] != "o1" {
			t.Fatalf("%s: got %+v ok=%v", c.subject, got, ok)
		}
		if got.Properties["environment"] != "production" || got.Properties["app"] != "api" || got.Properties["currency"] == nil {
			t.Fatalf("%s: tags missing: %v", c.subject, got.Properties)
		}
		body, _ := json.Marshal(got)
		if strings.Contains(string(body), "HC-1") || strings.Contains(string(body), "free text") {
			t.Fatalf("%s: leaked content: %s", c.subject, body)
		}
		again, _ := analyticsEvent(c.subject, []byte(c.payload), "msg-1", at, "production")
		if got.UUID == "" || again.UUID != got.UUID || !got.Timestamp.Equal(at) {
			t.Fatalf("%s: redelivery must dedupe: %s %s", c.subject, got.UUID, again.UUID)
		}
	}
	first, _ := analyticsEvent(SubjectPaymentSuccess, []byte(payment), "a", at, "production")
	second, _ := analyticsEvent(SubjectPaymentSuccess, []byte(payment), "b", at, "production")
	if first.UUID != second.UUID {
		t.Fatal("one order must count one payment")
	}
	for _, c := range [][2]string{{SubjectChefNewOrder, `{}`}, {SubjectOrderCreated, `not json`}, {SubjectOrderCreated, `{}`}} {
		if _, ok := analyticsEvent(c[0], []byte(c[1]), "m", at, "production"); ok {
			t.Fatalf("%v should be ignored", c)
		}
	}
}

func TestAnalyticsProductEvents(t *testing.T) {
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	domain := func(data string) string { return `{"type":"x","user_id":"chef-user","data":` + data + `}` }
	cases := []struct{ subject, payload, event, who string }{
		{signupSubject, `{"id":"c1","pool":"customer","when":"2026-12-24T10:00:00Z"}`, "signed_up", "c1"},
		{SubjectReviewPosted, domain(`{"order_id":"o1","rating":5}`), "review_received", "chef-user"},
		{SubjectMealPlanCreated, domain(`{"customer_id":"c1","chef_id":"k1","day_count":5,"total":900}`), "meal_plan_requested", "c1"},
		{SubjectMealPlanConfirmed, domain(`{"customer_id":"c1","chef_id":"k1"}`), "meal_plan_confirmed", "c1"},
		{SubjectCateringRequest, domain(`{"depositAmount":100,"eventType":"secret party","eventDate":"2026-12-31"}`), "catering_confirmed", "chef-user"},
		{SubjectCateringQuote, domain(`{"guestCount":20,"depositAmount":100}`), "catering_quote_accepted", "chef-user"},
		{SubjectSubscriptionCreated, domain(`{"subscriber_type":"chef","country_code":"IN"}`), "subscription_created", "chef-user"},
		{SubjectGroupOrderPlaced, domain(`{"order_id":"o1"}`), "group_order_placed", "chef-user"},
		{SubjectChefTipReceived, domain(`{"amount":50}`), "tip_received", "chef-user"},
		{SubjectLoyaltyRedeemed, domain(`{"points":100,"amount":10}`), "loyalty_redeemed", "chef-user"},
		{SubjectAccountDeleted, domain(`{"role":"customer","retention_days":30}`), "account_deletion_requested", "chef-user"},
		{SubjectCancellationRequested, domain(`{"order_id":"o1"}`), "cancellation_requested", "chef-user"},
		{SubjectOrderIssueReported, domain(`{"order_id":"o1","order_number":"HC-1","reason":"cold_food"}`), "order_issue_reported", "chef-user"},
		{SubjectDriverOnboardingSubmitted, domain(`{"partner_id":"p1","city":"Pune"}`), "driver_application_submitted", "chef-user"},
		{SubjectReferralRewarded, domain(`{"referrer_points":10}`), "referral_rewarded", "chef-user"},
		{SubjectApprovalCreated, domain(`{"type":"chef_onboarding","title":"Secret Kitchen"}`), "approval_requested", "chef-user"},
		{SubjectApprovalApproved, domain(`{"type":"chef_onboarding","chef_id":"k1","title":"Secret Kitchen","notes":"free text"}`), "approval_approved", "chef-user"},
		{SubjectApprovalRejected, domain(`{"type":"menu_item","chef_id":"k1","notes":"free text"}`), "approval_rejected", "chef-user"},
		{SubjectWeeklyMenuPublished, domain(`{"chef_id":"k1","chef_name":"Secret Kitchen"}`), "weekly_menu_published", "chef-user"},
		{SubjectDailyMenuPublished, domain(`{"chef_id":"k1","chef_name":"Secret Kitchen","date":"2026-12-31"}`), "daily_menu_published", "chef-user"},
		{SubjectChefPriceChanged, domain(`{"chef_id":"k1","item_name":"Secret Kitchen","old_price":10,"new_price":12}`), "menu_price_changed", "chef-user"},
		{SubjectChefArticlePublished, domain(`{"chef_id":"k1","title":"Secret Kitchen","slug":"secret party"}`), "article_published", "chef-user"},
		{SubjectChefAvailabilityChanged, `{"chefId":"k1","acceptingOrders":false}`, "kitchen_availability_changed", "k1"},
		{SubjectOrderReadyForPickup, `{"order_id":"o1","order_number":"HC-1","customer_id":"c1","chef_id":"k1"}`, "order_ready_for_pickup", "c1"},
		{SubjectOrderVoided, domain(`{"order_id":"o1","order_number":"HC-1","chef_id":"k1","reason":"closed","refunded":true}`), "order_voided", "chef-user"},
		{SubjectSubscriptionActivated, domain(`{"subscription_id":"s1"}`), "subscription_activated", "chef-user"},
		{SubjectSubscriptionCancelled, domain(`{"subscription_id":"s1","reason":"free text","refund_amount":5}`), "subscription_cancelled", "chef-user"},
		{SubjectMealSubscriptionCreated, domain(`{"chef_id":"k1","cycle_amount":500,"cadence":"weekly"}`), "meal_subscription_created", "chef-user"},
		{SubjectMealSubscriptionCancelled, domain(`{"chef_id":"k1"}`), "meal_subscription_cancelled", "chef-user"},
		{SubjectMealPlanCancelled, domain(`{"meal_plan_id":"m1","customer_id":"c1","chef_id":"k1","reason":"free text"}`), "meal_plan_cancelled", "c1"},
		{SubjectMealPlanPayoutReleased, domain(`{"meal_plan_id":"m1","dishName":"Secret Kitchen"}`), "meal_plan_payout_released", "chef-user"},
	}
	for _, c := range cases {
		got, ok := analyticsEvent(c.subject, []byte(c.payload), "msg-1", at, "production")
		if !ok || got.Event != c.event || got.DistinctID != c.who {
			t.Fatalf("%s: got %+v ok=%v", c.subject, got, ok)
		}
		body, _ := json.Marshal(got)
		for _, secret := range []string{"HC-1", "free text", "secret party", "Secret Kitchen", "Pune", "2026-12-31"} {
			if strings.Contains(string(body), secret) {
				t.Fatalf("%s: leaked %s: %s", c.subject, secret, body)
			}
		}
	}
}

func TestAnalyticsSkipsAmbiguousEvents(t *testing.T) {
	// A lapsed plan is published once to the customer and once to the chef.
	payload := `{"user_id":"chef-user","data":{"meal_plan_id":"m1","reason":"expired"}}`
	if got, ok := analyticsEvent(SubjectMealPlanCancelled, []byte(payload), "m", time.Now(), "production"); ok {
		t.Fatalf("counted twice: %+v", got)
	}
	got, ok := analyticsEvent(SubjectChefAvailabilityChanged, []byte(`{"chefId":"k1","acceptingOrders":true}`), "m", time.Now(), "production")
	if !ok || got.Properties["$process_person_profile"] != false || got.Properties["accepting_orders"] != true {
		t.Fatalf("kitchen id must not become a person: %+v", got)
	}
}

func TestSendAnalytics(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/i/v0/e/" {
			t.Errorf("path %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
	}))
	defer srv.Close()
	event := analyticsCapture{Event: "order_created", DistinctID: "c1", Properties: map[string]any{}}
	if err := sendAnalytics(t.Context(), srv.URL, "phc_x", event); err != nil {
		t.Fatal(err)
	}
	if got["api_key"] != "phc_x" || got["event"] != "order_created" || got["distinct_id"] != "c1" {
		t.Fatalf("body %v", got)
	}
}
