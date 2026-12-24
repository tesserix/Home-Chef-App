package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/models"
)

const (
	slaSupport = "support_queue"
	slaFssai   = "fssai_request"

	supportFirstReminder = 3 * time.Minute
	supportTicketAfter   = 10 * time.Minute

	fssaiUnworkedAfter  = 24 * time.Hour
	fssaiStalledAfter   = 72 * time.Hour
	fssaiChefChaseEvery = 48 * time.Hour
	fssaiMaxChefChases  = 3
)

var (
	supportNotify = SendSupportQueueNotice
	supportTicket = RaiseSupportQueueTicket
	fssaiNotify   = SendFssaiSlaNotice
)

func loadSLATimer(db *gorm.DB, kind, subject string) (*models.SLATimer, error) {
	var t models.SLATimer
	err := db.Where("kind = ? AND subject_id = ?", kind, subject).Take(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load %s timer %s: %w", kind, subject, err)
	}
	return &t, nil
}

func saveSLATimer(db *gorm.DB, t *models.SLATimer) error {
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "kind"}, {Name: "subject_id"}},
		UpdateAll: true,
	}).Create(t).Error; err != nil {
		return fmt.Errorf("save %s timer %s: %w", t.Kind, t.SubjectID, err)
	}
	return nil
}

// claimKey changes when a clock restarts, so its reminders are owed again.
func claimKey(t models.SLATimer) string {
	return fmt.Sprintf("%s@%d", t.SubjectID, t.Since.UnixNano())
}

func activeSLATimers(ctx context.Context, db *gorm.DB, kind string) []models.SLATimer {
	var timers []models.SLATimer
	if err := db.WithContext(ctx).Where("kind = ? AND active = ?", kind, true).
		Order("since ASC").Limit(reminderSweepBatch).Find(&timers).Error; err != nil {
		log.Printf("reminders: %s query: %v", kind, err)
	}
	return timers
}

func stopSLATimer(db *gorm.DB, t models.SLATimer) {
	if err := db.Model(&models.SLATimer{}).Where("kind = ? AND subject_id = ?", t.Kind, t.SubjectID).
		Update("active", false).Error; err != nil {
		log.Printf("reminders: stop %s %s: %v", t.Kind, t.SubjectID, err)
	}
}

func sweepSupportQueue(ctx context.Context, db *gorm.DB, now time.Time) {
	for _, t := range activeSLATimers(ctx, db, slaSupport) {
		var n SupportQueueNotice
		if err := json.Unmarshal([]byte(t.Payload), &n); err != nil {
			log.Printf("reminders: support payload %s: %v", t.SubjectID, err)
			stopSLATimer(db, t)
			continue
		}
		n.Waiting = now.Sub(t.Since)
		switch {
		case n.Waiting >= supportTicketAfter:
			claimAndSend(db, claimKey(t), "support_unattended", 0, func() error {
				n.Kind = SupportNoticeUnattended
				if err := supportNotify(ctx, n); err != nil {
					return err
				}
				if err := supportTicket(ctx, ticketInput(n)); err != nil {
					return err
				}
				stopSLATimer(db, t)
				return nil
			})
		case n.Waiting >= supportFirstReminder:
			claimAndSend(db, claimKey(t), "support_reminder", 0, func() error {
				n.Kind = SupportNoticeReminder
				return supportNotify(ctx, n)
			})
		}
	}
}

func sweepFssaiSLA(ctx context.Context, db *gorm.DB, now time.Time) {
	for _, t := range activeSLATimers(ctx, db, slaFssai) {
		var n FssaiNotice
		if err := json.Unmarshal([]byte(t.Payload), &n); err != nil {
			log.Printf("reminders: fssai payload %s: %v", t.SubjectID, err)
			stopSLATimer(db, t)
			continue
		}
		n.Waiting = now.Sub(t.Since)
		kind, attempt := "", 0
		switch {
		case t.AwaitingChef:
			attempt = min(int(n.Waiting/fssaiChefChaseEvery), fssaiMaxChefChases)
			if attempt > 0 {
				kind = FssaiNoticeChefChase
			}
		case n.Waiting >= fssaiStalledAfter:
			kind = FssaiNoticeStalled
		case n.Waiting >= fssaiUnworkedAfter:
			kind = FssaiNoticeUnworked
		}
		if kind == "" {
			continue
		}
		claimAndSend(db, claimKey(t), kind, attempt, func() error {
			n.Kind = kind
			return fssaiNotify(ctx, n)
		})
	}
}
