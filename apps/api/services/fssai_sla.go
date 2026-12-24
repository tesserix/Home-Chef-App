// FSSAI request SLA: NATS events set the clock, the reminder sweep sends the nudges.
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"time"

	"github.com/google/uuid"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

// RegisterFssaiSlaConsumers binds the durable consumer for filing-request
// events. Its own durable so an SLA backlog can never stall the notification
// consumers that share the stream.
func RegisterFssaiSlaConsumers(ctx context.Context, cm *ConsumerManager) error {
	return cm.RegisterAll(ctx, ConsumerSpec{
		Stream:   "FSSAI",
		Durable:  "fssai-request-sla",
		Subjects: []string{"fssai.request.>"},
		Handler:  handleFssaiRequestEvent,
	})
}

// Nudge kinds.
const (
	FssaiNoticeUnworked  = "unworked"
	FssaiNoticeStalled   = "stalled"
	FssaiNoticeChefChase = "chef_chase"
)

// FssaiNotice is one SLA nudge.
type FssaiNotice struct {
	Kind        string        `json:"kind"`
	RequestID   string        `json:"requestId"`
	ChefID      string        `json:"chefId"`
	UserID      string        `json:"userId"`
	KitchenName string        `json:"kitchenName"`
	Mode        string        `json:"mode"`
	Waiting     time.Duration `json:"waiting"`
}

// fssaiEventEnvelope is the Event shape PublishEvent writes, narrowed to the
// fields the SLA loop needs.
type fssaiEventEnvelope struct {
	Data struct {
		RequestID    string `json:"requestId"`
		ChefID       string `json:"chefId"`
		Status       string `json:"status"`
		KitchenName  string `json:"kitchenName"`
		Mode         string `json:"mode"`
		AwaitingChef bool   `json:"awaitingChef"`
	} `json:"data"`
	UserID string `json:"user_id"`
}

func handleFssaiRequestEvent(ctx context.Context, subject string, data []byte) error {
	var ev fssaiEventEnvelope
	if err := json.Unmarshal(data, &ev); err != nil {
		log.Printf("[fssai-sla] drop unparseable event on %s: %v", subject, err)
		return nil // malformed — retrying will never fix it
	}
	if ev.Data.RequestID == "" {
		return nil
	}
	return applyFssaiEvent(ev)
}

func applyFssaiEvent(ev fssaiEventEnvelope) error {
	timer, err := loadSLATimer(database.DB, slaFssai, ev.Data.RequestID)
	if err != nil {
		return err
	}
	if timer == nil {
		if ev.Data.Status != models.FssaiSubmitted {
			return nil
		}
		payload, err := json.Marshal(FssaiNotice{
			RequestID: ev.Data.RequestID, ChefID: ev.Data.ChefID, UserID: ev.UserID,
			KitchenName: ev.Data.KitchenName, Mode: ev.Data.Mode,
		})
		if err != nil {
			return fmt.Errorf("encode fssai timer: %w", err)
		}
		return saveSLATimer(database.DB, &models.SLATimer{Kind: slaFssai, SubjectID: ev.Data.RequestID,
			Payload: string(payload), Since: time.Now(), AwaitingChef: ev.Data.AwaitingChef, Active: true})
	}
	switch ev.Data.Status {
	case models.FssaiIssued, models.FssaiRejected, models.FssaiRefunded:
		timer.Active = false
	default:
		if timer.AwaitingChef == ev.Data.AwaitingChef {
			return nil
		}
		timer.AwaitingChef, timer.Since = ev.Data.AwaitingChef, time.Now()
	}
	return saveSLATimer(database.DB, timer)
}

// SendFssaiSlaNotice delivers one nudge — to the chef when we are waiting on
// them, to onboarding when the request is sitting unworked.
func SendFssaiSlaNotice(_ context.Context, n FssaiNotice) error {
	waited := int(n.Waiting.Hours())
	if n.Kind == FssaiNoticeChefChase {
		userID, err := uuid.Parse(n.UserID)
		if err != nil {
			return nil // nothing to notify without a user
		}
		svc := GetNotificationService()
		if svc == nil {
			return nil
		}
		return svc.SaveUserNotification(&models.Notification{
			UserID: userID,
			Type:   "fssai_request_reminder",
			Title:  "Your FSSAI application is waiting on you",
			Message: "We still need what we asked for before we can file your " +
				"registration. Open the app to send it.",
		})
	}

	// Staff-facing: the request is paid and nobody has moved it.
	subject := fmt.Sprintf("FSSAI request unworked for %dh — %s", waited, n.KitchenName)
	if n.Kind == FssaiNoticeStalled {
		subject = fmt.Sprintf("FSSAI request STALLED %dh — %s", waited, n.KitchenName)
	}
	svc := GetEmailService()
	if svc == nil {
		log.Printf("[fssai-sla] %s: %s (no email service)", n.Kind, subject)
		return nil
	}
	body := fmt.Sprintf(
		`<p>A paid FSSAI filing request has been waiting <strong>%d hours</strong>.</p>
<table cellpadding="6">
<tr><td>Kitchen</td><td>%s</td></tr>
<tr><td>Request</td><td>%s</td></tr>
<tr><td>Mode</td><td>%s</td></tr>
</table>
<p>The chef has paid and cannot be refunded. Open it in admin and move it on.</p>`,
		waited, html.EscapeString(n.KitchenName),
		html.EscapeString(n.RequestID), html.EscapeString(n.Mode))
	return svc.Send(FssaiOnboardingRecipient, subject, body)
}

// FssaiRequestsAwaitingAction is the reconciliation view the SLA is a backstop
// for: paid requests that have been sitting in one state too long. Read-only,
// used by admin tooling and by the ops runbook.
func FssaiRequestsAwaitingAction(olderThan time.Duration) ([]models.FssaiRequest, error) {
	cutoff := time.Now().UTC().Add(-olderThan)
	var rows []models.FssaiRequest
	err := database.DB.Preload("Documents").
		Where("status IN ? AND updated_at < ?",
			[]string{models.FssaiSubmitted, models.FssaiInProgress, models.FssaiMoreInfoRequired},
			cutoff).
		Order("updated_at ASC").Find(&rows).Error
	return rows, err
}
