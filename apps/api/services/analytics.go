package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/config"
)

const analyticsHost = "https://eu.i.posthog.com"

var analyticsEvents = map[string]string{
	SubjectOrderCreated:   "order_created",
	SubjectOrderUpdated:   "order_status_changed",
	SubjectOrderDelivered: "order_delivered",
	SubjectOrderCancelled: "order_cancelled",
	SubjectPaymentSuccess: "payment_succeeded",
	SubjectPaymentFailed:  "payment_failed",
}

type analyticsCapture struct {
	UUID       string         `json:"uuid"`
	Event      string         `json:"event"`
	DistinctID string         `json:"distinct_id"`
	Timestamp  time.Time      `json:"timestamp"`
	Properties map[string]any `json:"properties"`
}

// analyticsEvent copies an allowlist of fields, so no free text or order number leaves.
func analyticsEvent(subject string, payload []byte, msgID string, at time.Time, environment string) (analyticsCapture, bool) {
	name, ok := analyticsEvents[subject]
	if !ok {
		return analyticsCapture{}, false
	}
	var raw map[string]any
	if json.Unmarshal(payload, &raw) != nil {
		return analyticsCapture{}, false
	}
	fields := map[string]string{"order_id": "order_id", "chef_id": "chef_id", "status": "status", "total": "total", "currency": "currency", "fulfillment_type": "fulfillment_type"}
	customer := raw["customer_id"]
	if data, ok := raw["data"].(map[string]any); ok {
		customer, raw = raw["user_id"], data
		fields = map[string]string{"orderId": "order_id", "amount": "amount", "orderTotal": "total", "currency": "currency", "method": "payment_method"}
	}
	distinctID := fmt.Sprint(customer)
	if customer == nil || distinctID == uuid.Nil.String() {
		return analyticsCapture{}, false
	}
	properties := map[string]any{"environment": environment, "app": "api"}
	for from, to := range fields {
		if value, ok := raw[from]; ok {
			properties[to] = value
		}
	}
	// These happen once per order, so a repeat publish must not count twice.
	dedupe := msgID
	if name == "order_created" || name == "order_delivered" || name == "order_cancelled" || name == "payment_succeeded" {
		dedupe = name + fmt.Sprint(properties["order_id"])
	}
	return analyticsCapture{
		UUID:       uuid.NewSHA1(uuid.NameSpaceOID, []byte(dedupe)).String(),
		Event:      name,
		DistinctID: distinctID,
		Timestamp:  at,
		Properties: properties,
	}, true
}

func sendAnalytics(ctx context.Context, host, key string, event analyticsCapture) error {
	body, err := json.Marshal(struct {
		APIKey string `json:"api_key"`
		analyticsCapture
	}{key, event})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/i/v0/e/", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("analytics: status %d", res.StatusCode)
	}
	return nil
}

// captureAnalytics is best effort and never delays the outbox relay.
func captureAnalytics(ctx context.Context, subject string, payload []byte, msgID string, at time.Time) {
	if config.AppConfig == nil || config.AppConfig.PostHogKey == "" {
		return
	}
	key := config.AppConfig.PostHogKey
	event, ok := analyticsEvent(subject, payload, msgID, at, config.AppConfig.Environment)
	if !ok {
		return
	}
	go func() {
		if err := sendAnalytics(context.WithoutCancel(ctx), analyticsHost, key, event); err != nil {
			log.Printf("analytics: %s: %v", event.Event, err)
		}
	}()
}
