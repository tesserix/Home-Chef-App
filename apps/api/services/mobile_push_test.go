package services

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/homechef/api/models"
)

func TestMobilePushEventMetadata(t *testing.T) {
	original := map[string]any{"type": "other", "meal_plan_id": "plan"}
	data := typedPushData("meal_plan_confirmed", original)
	require.Equal(t, "other", original["type"])
	require.Equal(t, "plan", data["meal_plan_id"])
	require.Equal(t, "meal_plan_confirmed", data["type"])
	require.Equal(t, "review_posted", typedPushData("review_posted", nil)["type"])
	require.Equal(t, models.NotifCategoryOrder, notificationTypeCategory("group_order_locked"))
	require.Equal(t, models.NotifCategoryOrder, notificationTypeCategory("meal_plan_confirmed"))
	require.Equal(t, models.NotifCategoryFavorites, notificationTypeCategory("chef_price_drop"))
}

func TestMobilePushDeliveryOptions(t *testing.T) {
	order := mobileMessage("test", "Order", "Updated", map[string]string{"type": "order_status"})
	require.Equal(t, "order-updates", order.Android.Notification.ChannelID)
	require.Equal(t, "default", order.APNS.Payload.APS.Sound)
	require.Equal(t, "order_status", order.Data["type"])
	promo := mobileMessage("test", "Offer", "Available", map[string]string{"type": "promo"})
	require.Equal(t, "promotions", promo.Android.Notification.ChannelID)
	require.NotEqual(t, "high", promo.Android.Priority)
}

func TestPushRejectsInvalidServiceIdentity(t *testing.T) {
	t.Setenv("FCM_SERVICE_ACCOUNT_JSON", `{"type":"authorized_user"}`)
	_, _, err := firebaseSender("example")
	require.Error(t, err)
}

func TestPushVaultProtectsDeviceOwnershipAndRotation(t *testing.T) {
	t.Setenv("PUSH_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	db := setupDeviceDB(t)
	first, second := uuid.New(), uuid.New()
	const token = "registration-only-for-tests"
	require.NoError(t, SetDeviceToken(db, first, "a", "vendor", token))
	var stored string
	require.NoError(t, db.Table("user_devices").Pluck("fcm_token", &stored).Error)
	require.NotContains(t, stored, token)
	_, err := openDeviceToken(second, "a", stored)
	require.Error(t, err)
	require.NoError(t, SetDeviceToken(db, second, "b", "vendor", token))
	tokens, err := ActiveDeviceTokens(db, first)
	require.NoError(t, err)
	require.Empty(t, tokens)
	tokens, err = ActiveDeviceTokens(db, second)
	require.NoError(t, err)
	require.Equal(t, []string{token}, tokens)
	require.NoError(t, DropDeviceToken(db, second, token))
	tokens, err = ActiveDeviceTokens(db, second)
	require.NoError(t, err)
	require.Empty(t, tokens)
}

func TestPushVaultBootWithoutBootstrapCredential(t *testing.T) {
	t.Setenv("PUSH_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	db := setupDeviceDB(t)
	require.NoError(t, db.AutoMigrate(&models.PushCredential{}))
	raw := []byte("test-only-material")
	got, err := storedSender(db, raw)
	require.NoError(t, err)
	require.Equal(t, raw, got)
	got, err = storedSender(db, nil)
	require.NoError(t, err)
	require.Equal(t, raw, got)
	var row models.PushCredential
	require.NoError(t, db.First(&row).Error)
	require.NotContains(t, string(row.Ciphertext), string(raw))
	t.Setenv("PUSH_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)))
	_, err = storedSender(db, raw)
	require.Error(t, err)
}

func TestPushVaultLegacyBackfill(t *testing.T) {
	db := setupDeviceDB(t)
	id := uuid.New()
	require.NoError(t, db.Exec("CREATE TABLE users (id TEXT PRIMARY KEY, fcm_token TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO users (id, fcm_token) VALUES (?, ?)", id, "old-install").Error)
	require.NoError(t, db.Exec("INSERT INTO user_devices(id,user_id,device_id,fcm_token) VALUES(?,?,?,?)", uuid.New(), id, "phone", "legacy").Error)
	t.Setenv("PUSH_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32)))
	require.NoError(t, protectDeviceTokens(db))
	require.NoError(t, protectDeviceTokens(db))
	var legacy string
	require.NoError(t, db.Table("users").Pluck("fcm_token", &legacy).Error)
	require.NotContains(t, legacy, "old-install")
	original, err := openDeviceToken(id, "legacy-"+id.String(), legacy)
	require.NoError(t, err)
	require.Equal(t, "old-install", original)
	tokens, err := ActiveDeviceTokens(db, id)
	require.NoError(t, err)
	require.Equal(t, []string{"legacy"}, tokens)
	t.Setenv("PUSH_VAULT_KEY", "")
	t.Setenv("ENVIRONMENT", "production")
	require.Error(t, SetDeviceToken(db, id, "phone", "customer", "replacement"))
}

func TestPushUnavailableOnlyNoopsOutsideProduction(t *testing.T) {
	sender := &PushService{}
	t.Setenv("PUSH_VAULT_KEY", "")
	t.Setenv("ENVIRONMENT", "development")
	require.NoError(t, sender.sendToToken("test", "Title", "Body", nil))
	t.Setenv("ENVIRONMENT", "production")
	require.Error(t, sender.sendToToken("test", "Title", "Body", nil))
}
