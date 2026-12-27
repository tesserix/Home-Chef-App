package services

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/homechef/api/models"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

// The manual diagnostic has no recipient, token or message input. The digest
// pins the approved address without including the address in logs or dispatches.
const pushSmokeRecipient = "fce098c1385c85869da2a6ff454ca4bdbe8144746d81a8036ba158560ffe2e5f"

var ErrNoPushRegistration = errors.New("no active push registration")

// CheckMobilePush uses the existing vault without running startup migrations.
// A nil result means FCM accepted the message, not that the phone displayed it.
func CheckMobilePush(db *gorm.DB, app string) error {
	return sendPushSmoke(db, pushSmokeRecipient, app, func(token, app string) error {
		raw, err := storedSender(db, nil)
		if err != nil {
			return err
		}
		ctx := context.WithValue(db.Statement.Context, oauth2.HTTPClient, &http.Client{Timeout: 10 * time.Second})
		tokens, project, err := senderIdentity(ctx, raw, "https://www.googleapis.com/auth/firebase.messaging")
		if err != nil {
			return err
		}
		svc := PushService{available: true, tokens: tokens, projectID: project}
		return svc.sendToToken(token, "Fe3dr push test", "Test notification for the "+app+" app. No action needed.", map[string]string{"type": "push_test"})
	})
}

func sendPushSmoke(db *gorm.DB, digest, app string, send func(string, string) error) error {
	var pool models.AuthPool
	switch app {
	case "customer":
		pool = models.PoolCustomer
	case "vendor":
		pool = models.PoolBusiness
	default:
		return errors.New("unsupported push test app")
	}

	var device models.UserDevice
	result := db.Raw(`
		SELECT d.user_id, d.device_id, d.fcm_token
		FROM user_devices d JOIN users u ON u.id = d.user_id
		WHERE u.auth_pool = ? AND u.is_active AND u.deleted_at IS NULL
		  AND encode(sha256(convert_to(lower(u.email), 'UTF8')), 'hex') = ?
		  AND d.app = ? AND d.revoked_at IS NULL AND d.fcm_token <> ''
		ORDER BY d.last_seen_at DESC NULLS LAST, d.device_id
		LIMIT 1`, pool, digest, app).Scan(&device)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNoPushRegistration
	}
	token, err := openDeviceToken(device.UserID, device.DeviceID, device.FCMToken)
	if err != nil {
		return err
	}
	return send(token, app)
}
