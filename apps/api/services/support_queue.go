// Staff support-chat queue: first notice on arrival, later ones from the reminder sweep.
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"strings"
	"time"

	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

// Notice kinds sent to the staff mailbox.
const (
	SupportNoticeWaiting    = "waiting"
	SupportNoticeEscalated  = "escalated"
	SupportNoticeReminder   = "reminder"
	SupportNoticeUnattended = "unattended"
)

// SupportQueueNotice is one staff notice about a waiting chat.
type SupportQueueNotice struct {
	Kind           string        `json:"kind"`
	ConversationID string        `json:"conversationId"`
	TenantID       string        `json:"tenantId"`
	CaseID         string        `json:"caseId,omitempty"`
	Subject        string        `json:"subject,omitempty"`
	IntakeReason   string        `json:"intakeReason,omitempty"`
	CustomerName   string        `json:"customerName,omitempty"`
	CustomerEmail  string        `json:"customerEmail,omitempty"`
	Waiting        time.Duration `json:"waiting"`
}

// SupportQueueTicketInput describes the ticket raised for an unanswered chat.
type SupportQueueTicketInput struct {
	ConversationID, TenantID, CaseID, Subject string
	IntakeReason, CustomerName, CustomerEmail string
	WaitedSeconds                             int
}

func ticketInput(n SupportQueueNotice) SupportQueueTicketInput {
	return SupportQueueTicketInput{
		ConversationID: n.ConversationID, TenantID: n.TenantID, CaseID: n.CaseID, Subject: n.Subject,
		IntakeReason: n.IntakeReason, CustomerName: n.CustomerName, CustomerEmail: n.CustomerEmail,
		WaitedSeconds: int(n.Waiting.Seconds()),
	}
}

// Tenants otto scopes HomeChef conversations to. The vendor tenant keeps
// chef threads in their own queue lane (see otto TenantReasons).
const (
	OttoTenantCustomer = "homechef"
	OttoTenantVendor   = "homechef-vendor"
)

// ottoQueueEvent mirrors otto's event.QueueEvent wire payload.
type ottoQueueEvent struct {
	Event          string    `json:"event"`
	TenantID       string    `json:"tenant_id"`
	StoreID        string    `json:"store_id"`
	ConversationID string    `json:"conversation_id"`
	CaseID         string    `json:"case_id"`
	Status         string    `json:"status"`
	NeedsHuman     bool      `json:"needs_human"`
	Subject        string    `json:"subject"`
	IntakeReason   string    `json:"intake_reason"`
	CustomerName   string    `json:"customer_name"`
	CustomerEmail  string    `json:"customer_email"`
	AssigneeName   string    `json:"assignee_name"`
	OccurredAt     time.Time `json:"occurred_at"`
}

// RegisterSupportQueueConsumers binds the durable consumer for otto queue
// events. Call after the ConsumerManager is up; no-op error when the SUPPORT
// stream is missing (NATS down ⇒ caller already warned).
func RegisterSupportQueueConsumers(ctx context.Context, cm *ConsumerManager) error {
	return cm.RegisterAll(ctx, ConsumerSpec{
		Stream:  "SUPPORT",
		Durable: "support-queue-workers",
		Subjects: []string{
			"otto.support." + OttoTenantCustomer + ".>",
			"otto.support." + OttoTenantVendor + ".>",
		},
		Handler: handleOttoQueueEvent,
	})
}

func handleOttoQueueEvent(ctx context.Context, subject string, data []byte) error {
	var ev ottoQueueEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		log.Printf("[support-queue] drop unparseable event on %s: %v", subject, err)
		return nil // malformed — retrying will never fix it
	}
	if ev.ConversationID == "" {
		return nil
	}

	switch ev.Event {
	case "created", "escalated":
		return openSupportWait(ctx, ev)
	case "accepted", "closed":
		return database.DB.Model(&models.SLATimer{}).
			Where("kind = ? AND subject_id = ?", slaSupport, ev.ConversationID).
			Update("active", false).Error
	default:
		return nil
	}
}

func openSupportWait(ctx context.Context, ev ottoQueueEvent) error {
	n := SupportQueueNotice{
		Kind:           SupportNoticeWaiting,
		ConversationID: ev.ConversationID,
		TenantID:       ev.TenantID,
		CaseID:         ev.CaseID,
		Subject:        ev.Subject,
		IntakeReason:   ev.IntakeReason,
		CustomerName:   ev.CustomerName,
		CustomerEmail:  ev.CustomerEmail,
	}
	if ev.Event == "escalated" {
		n.Kind = SupportNoticeEscalated
	}
	timer, err := loadSLATimer(database.DB, slaSupport, ev.ConversationID)
	if err != nil {
		return err
	}
	if timer == nil || !timer.Active {
		payload, err := json.Marshal(n)
		if err != nil {
			return fmt.Errorf("encode support wait: %w", err)
		}
		timer = &models.SLATimer{Kind: slaSupport, SubjectID: ev.ConversationID,
			Payload: string(payload), Since: time.Now(), Active: true}
		if err := saveSLATimer(database.DB, timer); err != nil {
			return err
		}
	}
	claimAndSend(database.DB, claimKey(*timer), "support_"+n.Kind, 0, func() error {
		return supportNotify(ctx, n)
	})
	return nil
}

// SendSupportQueueNotice emails the staff mailbox about a queue transition.
func SendSupportQueueNotice(_ context.Context, n SupportQueueNotice) error {
	to := config.AppConfig.SupportStaffEmail
	if to == "" {
		return nil
	}

	lane := "Customer"
	if n.TenantID == OttoTenantVendor {
		lane = "Chef / vendor"
	}
	who := n.CustomerName
	if who == "" {
		who = "A user"
	}

	var subject, lead string
	switch n.Kind {
	case SupportNoticeEscalated:
		subject = fmt.Sprintf("[Support chat] Otto handed off %s — %s waiting", n.CaseID, who)
		lead = "Otto escalated this chat to a human. The customer is waiting in the live queue."
	case SupportNoticeReminder:
		subject = fmt.Sprintf("[Support chat] Still waiting %s — %s (%s)", n.CaseID, who, waitingLabel(n.Waiting))
		lead = "This chat has not been accepted yet. Please pick it up from the live-chat inbox."
	case SupportNoticeUnattended:
		subject = fmt.Sprintf("[Support chat] UNATTENDED %s — waiting %s", n.CaseID, waitingLabel(n.Waiting))
		lead = "SLA breach: nobody has accepted this chat. It needs attention now."
	default: // waiting
		subject = fmt.Sprintf("[Support chat] New chat in queue %s — %s", n.CaseID, who)
		lead = "A new support chat is waiting for a human in the live queue."
	}

	inboxURL := config.AppConfig.AdminLiveChatURL
	body := fmt.Sprintf(`
		<p>%s</p>
		<table cellpadding="4" style="border-collapse:collapse">
			<tr><td><b>Queue</b></td><td>%s</td></tr>
			<tr><td><b>Case</b></td><td>%s</td></tr>
			<tr><td><b>From</b></td><td>%s</td></tr>
			<tr><td><b>Reason</b></td><td>%s</td></tr>
			<tr><td><b>Subject</b></td><td>%s</td></tr>
		</table>
		<p><a href="%s">Open the live-chat inbox</a></p>`,
		html.EscapeString(lead),
		html.EscapeString(lane),
		html.EscapeString(n.CaseID),
		html.EscapeString(who),
		html.EscapeString(n.IntakeReason),
		html.EscapeString(n.Subject),
		inboxURL,
	)
	return GetEmailService().Send(to, subject, body)
}

// RaiseSupportQueueTicket materialises the ticket for a chat that waited past
// the queue timeout, then emails the staff mailbox with the ticket number.
// Idempotent on conversation_id — a retry returns the existing ticket.
func RaiseSupportQueueTicket(_ context.Context, in SupportQueueTicketInput) error {
	waited := time.Duration(in.WaitedSeconds) * time.Second
	who := in.CustomerName
	if who == "" {
		who = "A user"
	}
	subject := in.Subject
	if subject == "" {
		subject = "Support chat — no agent available"
	}
	desc := fmt.Sprintf(
		"Raised automatically: nobody accepted this live chat within %s.\n\nCase: %s\nFrom: %s\nTopic: %s\n\nThe full conversation is in the live-chat inbox.",
		waitingLabel(waited), in.CaseID, who, in.IntakeReason)

	ticket, created, err := CreateTicketFromConversation(database.DB, ChatTicketInput{
		ConversationID: in.ConversationID,
		TenantID:       in.TenantID,
		CaseID:         in.CaseID,
		CustomerName:   in.CustomerName,
		CustomerEmail:  in.CustomerEmail,
		Subject:        subject,
		Description:    desc,
		Priority:       models.TicketPriorityHigh,
	})
	if err != nil {
		return err
	}

	// Tell the admin a chat fell through to a ticket.
	if to := config.AppConfig.SupportStaffEmail; to != "" && created {
		lane := "Customer"
		if in.TenantID == OttoTenantVendor {
			lane = "Chef / vendor"
		}
		body := fmt.Sprintf(`
			<p>No agent accepted this chat within %s, so it was converted to a ticket.</p>
			<table cellpadding="4" style="border-collapse:collapse">
				<tr><td><b>Ticket</b></td><td>%s</td></tr>
				<tr><td><b>Queue</b></td><td>%s</td></tr>
				<tr><td><b>Case</b></td><td>%s</td></tr>
				<tr><td><b>From</b></td><td>%s</td></tr>
				<tr><td><b>Topic</b></td><td>%s</td></tr>
			</table>
			<p><a href="%s">Open the live-chat inbox</a></p>`,
			html.EscapeString(waitingLabel(waited)),
			html.EscapeString(ticket.TicketNumber),
			html.EscapeString(lane),
			html.EscapeString(in.CaseID),
			html.EscapeString(who),
			html.EscapeString(in.IntakeReason),
			config.AppConfig.AdminLiveChatURL,
		)
		if err := GetEmailService().Send(to,
			fmt.Sprintf("[Support chat] Unanswered — ticket %s raised", ticket.TicketNumber), body); err != nil {
			log.Printf("[support-queue] ticket notice email failed: %v", err)
		}
	}

	return nil
}

func waitingLabel(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	return strings.TrimSuffix(d.Round(time.Minute).String(), "0s")
}
