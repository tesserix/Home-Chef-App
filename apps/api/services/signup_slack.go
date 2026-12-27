package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const signupSubject = "slack.signup"

var signupHook = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Za-z0-9]+/[A-Za-z0-9]+/[A-Za-z0-9]+$`)

// Only the account ID, pool and time belong in the public support channel.
type signupNotice struct {
	ID    uuid.UUID `json:"id"`
	Pool  string    `json:"pool"`
	Event string    `json:"event,omitempty"`
	When  time.Time `json:"when"`
}

var signupApps = map[string]struct{ label, classification, link string }{
	"customer": {"Customer", "external", "https://fe3dr.com"},
	"internal": {"Admin", "internal", "https://appstoreconnect.apple.com/apps/6851064571/testflight/ios"},
	"business": {"Vendor", "partner", "https://vendors.fe3dr.com"},
	"delivery": {"Delivery", "driver", "https://delivery.fe3dr.com"},
}

func EnqueueSignup(tx *gorm.DB, u models.User) error {
	// A first vendor login is not a kitchen application.
	if u.AuthPool == models.PoolBusiness {
		return nil
	}
	if _, ok := signupApps[string(u.AuthPool)]; !ok || os.Getenv("SLACK_SIGNUP_WEBHOOK") == "" {
		return nil
	}
	id := u.ID.String()
	return enqueueOutbox(tx, signupSubject, "user", id, "signup-"+id, signupNotice{ID: u.ID, Pool: string(u.AuthPool), When: u.CreatedAt.UTC()})
}

// EnqueueFirstKitchenApplication runs inside the approval transaction for
// both new profiles and profiles previously created by a document upload.
func EnqueueFirstKitchenApplication(tx *gorm.DB, req models.ApprovalRequest) error {
	if os.Getenv("SLACK_SIGNUP_WEBHOOK") == "" || req.Type != models.ApprovalKitchenOnboarding || req.Status != models.ApprovalPending {
		return nil
	}
	var prior int64
	if err := tx.Model(&models.ApprovalRequest{}).
		Where("submitted_by_id = ? AND type = ? AND id <> ?", req.SubmittedByID, req.Type, req.ID).
		Count(&prior).Error; err != nil || prior > 0 {
		return err
	}
	id := req.SubmittedByID.String()
	notice := signupNotice{ID: req.SubmittedByID, Pool: "business", When: req.CreatedAt.UTC(), Event: "kitchen_application"}
	once := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "msg_id"}}, DoNothing: true})
	return enqueueOutbox(once, signupSubject, "user", id, "kitchen-application-"+id, notice)
}

func (n signupNotice) message() string {
	app := signupApps[n.Pool]
	if n.Event == "kitchen_application" {
		return fmt.Sprintf("*Kitchen application submitted*\n*App:* Fe3dr Vendor\n*Status:* Awaiting review\n*Submitted (UTC):* %s\n*User ID:* `%s`", n.When.UTC().Format(time.RFC3339), n.ID)
	}
	return fmt.Sprintf(":tada: *New Fe3dr signup*\n*App:* Fe3dr %s\n*Classification:* %s\n*Environment:* Production\n*Signed up (UTC):* %s\n*User ID:* `%s`\n<%s|Open Fe3dr %s>", app.label, app.classification, n.When.UTC().Format(time.RFC3339), n.ID, app.link, app.label)
}

// Never return transport errors containing the webhook credential to the retry log.
func postSignup(ctx context.Context, hook string, payload []byte, transport http.RoundTripper) error {
	var n signupNotice
	if !signupHook.MatchString(hook) || json.Unmarshal(payload, &n) != nil || n.ID == uuid.Nil || n.When.IsZero() || signupApps[n.Pool].label == "" {
		return errors.New("invalid signup notice or webhook configuration")
	}
	// An earlier release may still have first-login notices pending in the
	// outbox. Acknowledge them without sending a false application alert.
	if n.Pool == string(models.PoolBusiness) && n.Event == "" {
		return nil
	}
	if n.Event != "" && (n.Pool != string(models.PoolBusiness) || n.Event != "kitchen_application") {
		return errors.New("invalid signup notice event")
	}
	body, err := json.Marshal(map[string]any{"text": n.message(), "unfurl_links": false, "unfurl_media": false})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid Slack request")
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Slack delivery unavailable")
	}
	defer res.Body.Close()
	result, err := io.ReadAll(io.LimitReader(res.Body, 32))
	if res.StatusCode != 200 || err != nil || string(bytes.TrimSpace(result)) != "ok" {
		return fmt.Errorf("Slack delivery failed (HTTP %d)", res.StatusCode)
	}
	return nil
}
