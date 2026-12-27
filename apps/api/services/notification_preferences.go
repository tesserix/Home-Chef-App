package services

import (
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

// Channel identifies which transport we're considering for a given dispatch.
type Channel string

const (
	ChannelEmail Channel = "email"
	ChannelPush  Channel = "push"
	ChannelSMS   Channel = "sms"
)

// notificationTypeCategory maps a NotificationEvent.Data["type"] value to
// the coarse category the user toggles in their settings. New event types
// default to "account" if not listed here — adjust as new categories
// emerge rather than falling through silently.
func notificationTypeCategory(notifType string) models.NotificationCategory {
	switch notifType {
	case "chat", "pickup_uncollected", "ready_for_pickup", "pickup_reminder", "confirm_receipt",
		"group_order_locked", "group_order_placed", "group_order_cancelled",
		"meal_plan_request", "meal_plan_accepted", "meal_plan_modified", "meal_plan_confirmed",
		"meal_plan_day_prepared", "meal_plan_day_delivered", "meal_plan_day_failed", "meal_plan_day_skip_requested",
		"meal_plan_day_skip_declined", "meal_plan_cancelled", "meal_plan_completed", "meal_plan_chef_reminder",
		"meal_subscription", "order_issue_reported", "order_confirmation", "order_status", "order_cancelled", "order_voided", "order_delivered", "cancellation_resolved":
		return models.NotifCategoryOrder
	case "new_order", "chef_new_order", "accept_reminder", "chef_verified", "chef_rejected", "review_posted", "meal_plan_day_skipped_chef", "cancellation_requested":
		return models.NotifCategoryChef
	case "delivery_assigned", "delivery_picked_up", "delivery_arrived":
		return models.NotifCategoryDelivery
	case "promo", "marketing":
		return models.NotifCategoryMarketing
	case "weekly_menu_published", "daily_menu_published", "chef_open", "chef_price_drop", "chef_article_published":
		return models.NotifCategoryFavorites
	// Money in either direction. These used to fall through to "account", so a
	// user who muted account notifications stopped hearing about their own
	// refunds and payouts — see NotifCategoryPayment.
	case "refund_choice", "meal_plan_day_refunded", "meal_plan_payout_released", "payment_success", "payment_failed", "payment_refunded",
		"delivery_fee_refund", "cancellation_refund",
		"payout_hold_release_eligible", "payout_hold_released", "payout_hold_disputed",
		"earnings_threshold_met", "tip_received",
		"loyalty_earned", "loyalty_redeemed", "referral_rewarded":
		return models.NotifCategoryPayment
	default:
		return models.NotifCategoryAccount
	}
}

// ShouldSend looks up the user's NotificationPreference for the given
// category + channel. Missing row = default (see models.DefaultNotificationPreference).
// Returns true when the channel is enabled for the user.
func ShouldSend(userID uuid.UUID, category models.NotificationCategory, channel Channel) bool {
	var pref models.NotificationPreference
	err := database.DB.
		Where("user_id = ? AND category = ?", userID, category).
		First(&pref).Error
	if err != nil {
		pref = models.DefaultNotificationPreference(category)
	}
	switch channel {
	case ChannelEmail:
		return pref.EmailEnabled
	case ChannelPush:
		return pref.PushEnabled
	case ChannelSMS:
		return pref.SMSEnabled
	}
	return false
}

// ShouldSendForType is a convenience that maps a NotificationEvent.Data["type"]
// to its category and evaluates ShouldSend in one call.
func ShouldSendForType(userID uuid.UUID, notifType string, channel Channel) bool {
	return ShouldSend(userID, notificationTypeCategory(notifType), channel)
}

// GetUserPreferences returns every category with the effective settings
// (DB row if present, defaults otherwise). Handy for the profile UI so the
// client can show the whole grid in one payload.
func GetUserPreferences(userID uuid.UUID) []models.NotificationPreference {
	var stored []models.NotificationPreference
	database.DB.Where("user_id = ?", userID).Find(&stored)
	byCat := make(map[models.NotificationCategory]models.NotificationPreference, len(stored))
	for _, p := range stored {
		byCat[p.Category] = p
	}

	out := make([]models.NotificationPreference, 0, len(models.AllNotificationCategories()))
	for _, cat := range models.AllNotificationCategories() {
		if p, ok := byCat[cat]; ok {
			out = append(out, p)
			continue
		}
		def := models.DefaultNotificationPreference(cat)
		def.UserID = userID
		out = append(out, def)
	}
	return out
}

// UpsertUserPreference creates or updates a single category's row for a user.
func UpsertUserPreference(userID uuid.UUID, cat models.NotificationCategory, email, push, sms bool) error {
	var pref models.NotificationPreference
	err := database.DB.
		Where("user_id = ? AND category = ?", userID, cat).
		First(&pref).Error
	if err != nil {
		pref = models.NotificationPreference{
			UserID:       userID,
			Category:     cat,
			EmailEnabled: email,
			PushEnabled:  push,
			SMSEnabled:   sms,
		}
		return database.DB.Create(&pref).Error
	}
	pref.EmailEnabled = email
	pref.PushEnabled = push
	pref.SMSEnabled = sms
	return database.DB.Save(&pref).Error
}
