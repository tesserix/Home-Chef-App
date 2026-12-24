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

	signupSubject:                    "signed_up",
	SubjectReviewPosted:              "review_received",
	SubjectMealPlanCreated:           "meal_plan_requested",
	SubjectMealPlanConfirmed:         "meal_plan_confirmed",
	SubjectCateringRequest:           "catering_confirmed",
	SubjectCateringQuote:             "catering_quote_accepted",
	SubjectSubscriptionCreated:       "subscription_created",
	SubjectGroupOrderPlaced:          "group_order_placed",
	SubjectChefTipReceived:           "tip_received",
	SubjectLoyaltyRedeemed:           "loyalty_redeemed",
	SubjectAccountDeleted:            "account_deletion_requested",
	SubjectCancellationRequested:     "cancellation_requested",
	SubjectOrderIssueReported:        "order_issue_reported",
	SubjectDriverOnboardingSubmitted: "driver_application_submitted",
	SubjectReferralRewarded:          "referral_rewarded",
	SubjectApprovalCreated:           "approval_requested",
	SubjectApprovalApproved:          "approval_approved",
	SubjectApprovalRejected:          "approval_rejected",
	SubjectWeeklyMenuPublished:       "weekly_menu_published",
	SubjectDailyMenuPublished:        "daily_menu_published",
	SubjectChefPriceChanged:          "menu_price_changed",
	SubjectChefArticlePublished:      "article_published",
	SubjectChefAvailabilityChanged:   "kitchen_availability_changed",
	SubjectOrderReadyForPickup:       "order_ready_for_pickup",
	SubjectOrderVoided:               "order_voided",
	SubjectSubscriptionActivated:     "subscription_activated",
	SubjectSubscriptionCancelled:     "subscription_cancelled",
	SubjectMealSubscriptionCreated:   "meal_subscription_created",
	SubjectMealSubscriptionCancelled: "meal_subscription_cancelled",
	SubjectMealPlanCancelled:         "meal_plan_cancelled",
	SubjectMealPlanPayoutReleased:    "meal_plan_payout_released",
}

var orderFields = map[string]string{"order_id": "order_id", "chef_id": "chef_id", "status": "status", "total": "total", "currency": "currency", "fulfillment_type": "fulfillment_type"}

// domainFields lists enums, amounts and ids only; titles, cities and dates stay out.
var domainFields = map[string]string{
	"orderId": "order_id", "order_id": "order_id", "chef_id": "chef_id", "amount": "amount", "orderTotal": "total", "total": "total",
	"currency": "currency", "method": "payment_method", "rating": "rating", "guestCount": "guest_count", "depositAmount": "deposit_amount",
	"subscriber_type": "subscriber_type", "country_code": "country_code", "day_count": "day_count", "points": "points",
	"role": "role", "type": "approval_type", "old_price": "old_price", "new_price": "new_price",
	"cycle_amount": "cycle_amount", "cadence": "cadence",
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
	fields := orderFields
	customer := raw["customer_id"]
	if data, ok := raw["data"].(map[string]any); ok {
		customer, raw, fields = raw["user_id"], data, domainFields
		// Some events are addressed to the chef; the customer is still the actor.
		if id, ok := data["customer_id"]; ok {
			customer = id
		}
	}
	switch subject {
	case signupSubject:
		customer, fields = raw["id"], map[string]string{"pool": "app_pool"}
	case SubjectChefAvailabilityChanged:
		customer, fields = raw["chefId"], map[string]string{"chefId": "chef_id", "acceptingOrders": "accepting_orders"}
	case SubjectMealPlanCancelled:
		if _, ok := raw["customer_id"]; !ok {
			return analyticsCapture{}, false
		}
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
	// Elsewhere "reason" is typed by a person.
	if subject == SubjectOrderIssueReported || subject == SubjectOrderVoided {
		properties["reason"] = raw["reason"]
	}
	// A kitchen id is not a signed-in account.
	if subject == SubjectChefAvailabilityChanged {
		properties["$process_person_profile"] = false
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
