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
)

const signupSubject = "slack.signup"

var signupHook = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Za-z0-9]+/[A-Za-z0-9]+/[A-Za-z0-9]+$`)

// Only the account ID, pool and time belong in the public support channel.
type signupNotice struct {
	ID   uuid.UUID `json:"id"`
	Pool string    `json:"pool"`
	When time.Time `json:"when"`
}

var signupApps = map[string]struct{ label, classification, link string }{
	"customer": {"Customer", "external", "https://fe3dr.com"},
	"internal": {"Admin", "internal", "https://appstoreconnect.apple.com/apps/6851064571/testflight/ios"},
	"business": {"Vendor", "partner", "https://vendors.fe3dr.com"},
	"delivery": {"Delivery", "driver", "https://delivery.fe3dr.com"},
}

func EnqueueSignup(tx *gorm.DB, u models.User) error {
	if _, ok := signupApps[string(u.AuthPool)]; !ok || os.Getenv("SLACK_SIGNUP_WEBHOOK") == "" {
		return nil
	}
	id := u.ID.String()
	return enqueueOutbox(tx, signupSubject, "user", id, "signup-"+id, signupNotice{u.ID, string(u.AuthPool), u.CreatedAt.UTC()})
}

func (n signupNotice) message() string {
	app := signupApps[n.Pool]
	return fmt.Sprintf(":tada: *New Fe3dr signup*\n*App:* Fe3dr %s\n*Classification:* %s\n*Environment:* Production\n*Signed up (UTC):* %s\n*User ID:* `%s`\n<%s|Open Fe3dr %s>", app.label, app.classification, n.When.UTC().Format(time.RFC3339), n.ID, app.link, app.label)
}

// Never return transport errors containing the webhook credential to the retry log.
func postSignup(ctx context.Context, hook string, payload []byte, transport http.RoundTripper) error {
	var n signupNotice
	if !signupHook.MatchString(hook) || json.Unmarshal(payload, &n) != nil || n.ID == uuid.Nil || n.When.IsZero() || signupApps[n.Pool].label == "" {
		return errors.New("invalid signup notice or webhook configuration")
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
