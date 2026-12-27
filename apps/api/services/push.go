package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"gorm.io/gorm"

	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
)

// ErrPushTokenInvalid marks a token FCM has PERMANENTLY rejected: the device
// uninstalled, the token rotated, or the stored value isn't a token at all.
//
// This has to be distinguishable from a transient FCM failure. Every 4xx used
// to surface as one opaque error, so notify-dispatch burned all 5 retries on a
// token that could never work and dead-lettered — while the dead token stayed in
// users.fcm_token, so every later notification for that user failed the same way
// forever. Once a token is invalid the only correct move is to drop it and let
// the app re-register on next launch (usePushToken registers on every cold
// start), so callers treat this as terminal-but-handled rather than retryable.
var ErrPushTokenInvalid = errors.New("push: fcm token invalid")

// fcmErrorEnvelope is the slice of FCM's HTTP v1 error body we act on.
type fcmErrorEnvelope struct {
	Error struct {
		Code    int    `json:"code"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Details []struct {
			Type      string `json:"@type"`
			ErrorCode string `json:"errorCode"`
		} `json:"details"`
	} `json:"error"`
}

// isInvalidTokenResponse reports whether an FCM error is a permanent verdict on
// the TOKEN (as opposed to our auth, quota, or a bad payload).
//
// Two shapes matter:
//   - 404 / UNREGISTERED — the token was valid and no longer is (uninstall,
//     rotation). FCM's documented signal to delete it.
//   - 400 / INVALID_ARGUMENT where the complaint is about the token itself,
//     e.g. "The registration token is not a valid FCM registration token".
//
// The INVALID_ARGUMENT check is deliberately narrow: that status also covers a
// malformed payload, which is OUR bug and must stay retryable/visible rather
// than silently costing the user their token.
func isInvalidTokenResponse(statusCode int, body []byte) bool {
	var env fcmErrorEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return false
	}
	code := env.Error.Status
	for _, d := range env.Error.Details {
		if d.ErrorCode != "" {
			code = d.ErrorCode
			break
		}
	}
	switch code {
	case "UNREGISTERED":
		return true
	case "INVALID_ARGUMENT":
		// Only when FCM names the registration token as the offender.
		return strings.Contains(env.Error.Message, "registration token")
	}
	// Fall back to the status code for UNREGISTERED bodies that omit details.
	return statusCode == http.StatusNotFound && strings.Contains(env.Error.Message, "registration token")
}

// clearInvalidFCMToken drops the one token FCM has rejected so the row stops
// poisoning every future send, leaving the account's other devices deliverable.
// Best-effort: failing to clear must not turn a handled terminal case back into
// a retry.
func clearInvalidFCMToken(db *gorm.DB, userID uuid.UUID, token string, reason error) {
	log.Printf("Push: clearing invalid FCM token for user %s (%v)", userID, reason)
	if err := DropDeviceToken(db, userID, token); err != nil {
		log.Printf("Push: failed to clear invalid FCM token for user %s: %v", userID, err)
		CaptureBackgroundError(err)
	}
}

// fanOutPush delivers to every device the account is signed in on (#1164).
//
// Three rules, each earned from the single-token behaviour this replaces:
// one device's dead token is pruned and does not fail the send; one device's
// transient failure does not abort delivery to the others; and a transient
// failure is never mistaken for a dead token, since pruning on a blip costs the
// user push until the app happens to re-register.
func fanOutPush(db *gorm.DB, userID uuid.UUID, send func(token string) error) error {
	tokens, err := ActiveDeviceTokens(db, userID)
	if err != nil {
		return fmt.Errorf("push: loading devices for user %s: %w", userID, err)
	}
	if len(tokens) == 0 {
		log.Printf("Push skipped: user %s has no registered device", userID)
		return nil
	}

	var lastErr error
	for _, token := range tokens {
		switch err := send(token); {
		case err == nil:
		case errors.Is(err, ErrPushTokenInvalid):
			clearInvalidFCMToken(db, userID, token, err)
		default:
			log.Printf("Push failed for user %s on one device: %v", userID, err)
			lastErr = err
		}
	}
	return lastErr
}

// PushService handles sending push notifications via FCM HTTP v1 API
type PushService struct {
	projectID string
	tokens    oauth2.TokenSource
	available bool
	mu        sync.RWMutex
}

var (
	pushService *PushService
	pushOnce    sync.Once
)

// GetPushService returns the singleton push service
func GetPushService() *PushService {
	pushOnce.Do(func() {
		pushService = &PushService{}
	})
	return pushService
}

// Prefer the configured Firebase project. Storage may live in another project.
func InitPushService() error {
	project := config.AppConfig.FirebaseProjectID
	if project == "" {
		project = config.AppConfig.GCSProjectID
	}
	tokens, project, err := firebaseSender(project)
	if err != nil {
		return err
	}
	if os.Getenv("PUSH_VALIDATE_SENDER") == "true" {
		check := &PushService{available: true, tokens: tokens, projectID: project}
		if err := check.dispatch(fcmMessage{ValidateOnly: true, Message: fcmMessageBody{
			Topic: "fe3dr-sender-validation", Data: map[string]string{"type": "validation"},
		}}); err != nil {
			return err
		}
	}
	if err := protectDeviceTokens(database.DB); err != nil {
		return err
	}
	svc := GetPushService()
	svc.mu.Lock()
	defer svc.mu.Unlock()
	svc.tokens, svc.projectID, svc.available = tokens, project, true
	log.Printf("Push notification service initialised (FCM project=%s)", project)
	return nil
}

func firebaseSender(project string) (oauth2.TokenSource, string, error) {
	const scope = "https://www.googleapis.com/auth/firebase.messaging"
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Timeout: 10 * time.Second})
	if protectPush() || os.Getenv("FCM_SERVICE_ACCOUNT_JSON") != "" {
		bootstrap := []byte(os.Getenv("FCM_SERVICE_ACCOUNT_JSON"))
		if len(bootstrap) != 0 {
			if _, _, err := senderIdentity(ctx, bootstrap, scope); err != nil {
				return nil, "", err
			}
		}
		raw, err := storedSender(database.DB, bootstrap)
		if err != nil {
			return nil, "", err
		}
		return senderIdentity(ctx, raw, scope)
	}
	creds, err := google.FindDefaultCredentials(ctx, scope)
	if err != nil {
		return nil, "", errors.New("Firebase sender credentials unavailable")
	}
	return creds.TokenSource, project, nil
}

func senderIdentity(ctx context.Context, raw []byte, scope string) (oauth2.TokenSource, string, error) {
	var identity struct {
		Project string `json:"project_id"`
	}
	cfg, err := google.JWTConfigFromJSON(raw, scope)
	if err != nil || json.Unmarshal(raw, &identity) != nil || identity.Project != "tesseracthub-480811" ||
		cfg.Email != "fe3dr-push-prod@tesseracthub-480811.iam.gserviceaccount.com" || len(cfg.PrivateKey) == 0 || cfg.TokenURL != "https://oauth2.googleapis.com/token" {
		return nil, "", errors.New("invalid Firebase sender configuration")
	}
	return cfg.TokenSource(ctx), identity.Project, nil
}

// fcmMessage is the FCM HTTP v1 request envelope
type fcmMessage struct {
	Message      fcmMessageBody `json:"message"`
	ValidateOnly bool           `json:"validate_only,omitempty"`
}

type fcmMessageBody struct {
	Token        string            `json:"token,omitempty"`
	Topic        string            `json:"topic,omitempty"`
	Notification *fcmNotification  `json:"notification,omitempty"`
	Data         map[string]string `json:"data,omitempty"`
	Android      *fcmAndroid       `json:"android,omitempty"`
	APNS         *fcmAPNS          `json:"apns,omitempty"`
}

// fcmAndroid carries Android-specific message options for actionable notifications.
type fcmAndroid struct {
	Priority     string           `json:"priority,omitempty"` // "high"
	Notification *fcmAndroidNotif `json:"notification,omitempty"`
}

type fcmAndroidNotif struct {
	ChannelID string `json:"channel_id,omitempty"`
	Sound     string `json:"sound,omitempty"`
	Priority  string `json:"notification_priority,omitempty"` // "PRIORITY_MAX"
}

// fcmAPNS carries Apple Push Notification Service options for actionable notifications.
type fcmAPNS struct {
	Payload *fcmAPNSPayload   `json:"payload,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type fcmAPNSPayload struct {
	APS *fcmAPS `json:"aps,omitempty"`
}

type fcmAPS struct {
	Category         string `json:"category,omitempty"`          // iOS notification category identifier
	Sound            string `json:"sound,omitempty"`             // "default"
	ContentAvailable int    `json:"content-available,omitempty"` // 1 for background updates
}

type fcmNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (s *PushService) getAccessToken() (string, error) {
	tok, err := s.tokens.Token()
	if err != nil {
		return "", errors.New("push: could not authorize Firebase sender")
	}
	return tok.AccessToken, nil
}

// sendFCMMessage sends a fully-constructed fcmMessageBody to FCM HTTP v1 API.
// Both sendToToken and SendActionablePush use this shared path.
func (s *PushService) sendFCMMessage(body *fcmMessageBody) error {
	return s.dispatch(fcmMessage{Message: *body})
}

func (s *PushService) dispatch(msg fcmMessage) error {
	s.mu.RLock()
	available := s.available
	s.mu.RUnlock()

	if !available {
		if !protectPush() {
			return nil
		}
		return errors.New("push: Firebase sender unavailable")
	}

	accessToken, err := s.getAccessToken()
	if err != nil {
		return err
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("push: failed to marshal message: %w", err)
	}

	url := fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", s.projectID)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("push: failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("push: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		// Separate "this token is dead" from "this send failed". Only the
		// caller knows which user owns the token, so flag it and let them prune.
		if isInvalidTokenResponse(resp.StatusCode, respBody) {
			return fmt.Errorf("%w (FCM %d)", ErrPushTokenInvalid, resp.StatusCode)
		}
		return fmt.Errorf("push: FCM returned status %d", resp.StatusCode)
	}

	return nil
}

func mobileMessage(token, title, body string, data map[string]string) *fcmMessageBody {
	channel, priority := "order-updates", "high"
	if data["type"] == "promo" || data["type"] == "marketing" {
		channel, priority = "promotions", "normal"
	}
	return &fcmMessageBody{
		Token:        token,
		Notification: &fcmNotification{Title: title, Body: body},
		Data:         data,
		Android: &fcmAndroid{
			Priority:     priority,
			Notification: &fcmAndroidNotif{ChannelID: channel, Sound: "default"},
		},
		APNS: &fcmAPNS{Payload: &fcmAPNSPayload{APS: &fcmAPS{Sound: "default"}}},
	}
}

func (s *PushService) sendToToken(token, title, body string, data map[string]string) error {
	return s.sendFCMMessage(mobileMessage(token, title, body, data))
}

// SendPushNotification notifies every device the user is signed in on.
//
// A dead token is dropped and reported as success so the consumer doesn't retry
// an impossible send into the DLQ; the app re-registers on its next launch.
func SendPushNotification(userID uuid.UUID, title, body string, data map[string]string) error {
	if database.DB == nil {
		return nil // DB not initialised (e.g. unit tests) — push is best-effort, never fatal
	}
	svc := GetPushService()
	return fanOutPush(database.DB, userID, func(token string) error {
		return svc.sendToToken(token, title, body, data)
	})
}

// SendActionablePush sends a push notification with platform-specific action metadata.
// Use for vendor new-order notifications that need lock-screen Accept/Reject buttons.
// androidChannelID: e.g. "new-orders"; iosCategory: e.g. "new_order"
func SendActionablePush(userID uuid.UUID, title, body, androidChannelID, iosCategory string, data map[string]string) error {
	if database.DB == nil {
		return nil
	}
	if !ShouldSendForType(userID, data["type"], ChannelPush) || !ChefAllowsPush(userID, data["type"]) {
		return nil
	}
	svc := GetPushService()
	return fanOutPush(database.DB, userID, func(token string) error {
		return svc.sendFCMMessage(&fcmMessageBody{
			Token:        token,
			Notification: &fcmNotification{Title: title, Body: body},
			Data:         data,
			Android: &fcmAndroid{
				Priority: "high",
				Notification: &fcmAndroidNotif{
					ChannelID: androidChannelID,
					Sound:     "default",
					Priority:  "PRIORITY_MAX",
				},
			},
			APNS: &fcmAPNS{
				Payload: &fcmAPNSPayload{
					APS: &fcmAPS{
						Category: iosCategory,
						Sound:    "default",
					},
				},
			},
		})
	})
}

// SubscribeToFCMTopic adds the device token to a topic so it receives
// topic broadcasts. Used by the notification-preferences handler when
// a chef opts INTO a category. No-op when the push service isn't
// configured — local dev without GCP creds shouldn't fail on FCM ops.
//
// The Firebase Instance ID (IID) API takes batches of up to 1000 tokens
// per call; for single-token mobile-driven flows we just send one.
func SubscribeToFCMTopic(token, topic string) error {
	return iidTopicCall("POST", token, topic)
}

// UnsubscribeFromFCMTopic is SubscribeToFCMTopic's pair — used when a
// chef opts OUT of a category. Errors are surfaced to the caller so
// they can decide whether to log + move on (the prefs handler does).
func UnsubscribeFromFCMTopic(token, topic string) error {
	return iidTopicCall("DELETE", token, topic)
}

// iidTopicCall hits the Firebase Instance ID batchAdd / batchRemove
// endpoint with a one-token batch. Returns nil on 2xx or when the
// push service is disabled; surfaces transport errors and non-2xx
// status otherwise so the caller can record metrics.
func iidTopicCall(method, token, topic string) error {
	svc := GetPushService()
	svc.mu.RLock()
	available := svc.available
	svc.mu.RUnlock()
	if !available {
		return nil
	}
	if token == "" || topic == "" {
		return fmt.Errorf("fcm topic call: token and topic required")
	}

	accessToken, err := svc.getAccessToken()
	if err != nil {
		return fmt.Errorf("fcm topic call: access token: %w", err)
	}

	// Escape the token before splicing it into the path — it's caller-supplied
	// and could otherwise inject extra path segments into the IID URL.
	endpoint := "https://iid.googleapis.com/iid/v1/" + url.PathEscape(token) + "/rel/topics/" + topic
	req, err := http.NewRequest(method, endpoint, nil)
	if err != nil {
		return fmt.Errorf("fcm topic call: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("access_token_auth", "true")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm topic call: http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("fcm topic call: status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

// SendPushToMultiple sends a push notification to multiple users, reaching
// every device each of them is signed in on.
//
// One user's failure must not abort the rest and must not re-drive a retry that
// would re-notify everyone already delivered to, so errors are collected rather
// than returned early.
func SendPushToMultiple(userIDs []uuid.UUID, title, body string, data map[string]string) error {
	if database.DB == nil {
		return nil
	}
	svc := GetPushService()
	var lastErr error
	for _, userID := range userIDs {
		err := fanOutPush(database.DB, userID, func(token string) error {
			return svc.sendToToken(token, title, body, data)
		})
		if err != nil {
			log.Printf("Push failed for user %s: %v", userID, err)
			lastErr = err
		}
	}
	return lastErr
}
