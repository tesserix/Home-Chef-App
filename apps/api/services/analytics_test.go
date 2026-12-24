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
