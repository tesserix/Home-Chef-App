package services

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/models"
)

var kitchenHours = [...]int{8, 12, 18, 28}
var ErrReviewClosed = errors.New("review unavailable")
var ErrReviewCooldown = errors.New("no reminder due")

type ReviewWindow struct {
	Submitted time.Time  `json:"submitted"`
	Next      *time.Time `json:"next,omitempty"`
	CanRemind bool       `json:"canRemind"`
	Stage     int        `json:"stage"`
}

// A late sweep sends only the newest due milestone. Automatic notices advance
// ReminderCount. LastRemindedAt records the vendor's independent follow-up.
func KitchenWindow(a models.ApprovalRequest, now time.Time) *ReviewWindow {
	if a.Type != models.ApprovalKitchenOnboarding || a.Status != models.ApprovalPending {
		return nil
	}
	w := &ReviewWindow{Submitted: a.CreatedAt}
	for i, h := range kitchenHours {
		at := a.CreatedAt.Add(time.Duration(h) * time.Hour)
		if now.Before(at) {
			w.Next = &at
			break
		}
		w.Stage = i + 1
		w.CanRemind = a.LastRemindedAt == nil || a.LastRemindedAt.Before(at)
	}
	return w
}

func SweepKitchenReviews(db *gorm.DB, now time.Time) error {
	var ids []uuid.UUID
	q := db.Model(&models.ApprovalRequest{}).
		Where("type = ? AND status = ?", models.ApprovalKitchenOnboarding, models.ApprovalPending)
	due := db.Session(&gorm.Session{NewDB: true})
	for i, hour := range kitchenHours {
		due = due.Or("reminder_count = ? AND created_at <= ?", i, now.Add(-time.Duration(hour)*time.Hour))
	}
	if err := q.Where(due).Order("created_at").Limit(100).Pluck("id", &ids).Error; err != nil {
		return err
	}
	var first error
	for _, id := range ids {
		err := notifyKitchen(db, id, nil, now)
		if err != nil && !errors.Is(err, ErrReviewClosed) && !errors.Is(err, ErrReviewCooldown) && first == nil {
			first = err
		}
	}
	return first
}

func RemindKitchen(db *gorm.DB, id, owner uuid.UUID, now time.Time) error {
	if owner == uuid.Nil {
		return ErrReviewClosed
	}
	return notifyKitchen(db, id, &owner, now)
}

func notifyKitchen(db *gorm.DB, id uuid.UUID, owner *uuid.UUID, now time.Time) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var a models.ApprovalRequest
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id)
		if owner != nil {
			q = q.Where("submitted_by_id = ?", *owner)
		}
		if err := q.First(&a).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrReviewClosed
			}
			return err
		}
		w := KitchenWindow(a, now)
		if w == nil || a.ChefID == nil {
			return ErrReviewClosed
		}
		updates := map[string]any{}
		title := "Kitchen application awaiting review"
		if owner == nil {
			if w.Stage <= a.ReminderCount {
				return ErrReviewCooldown
			}
			updates["reminder_count"] = w.Stage
		} else {
			if !w.CanRemind {
				return ErrReviewCooldown
			}
			updates["last_reminded_at"] = now
			title = "Vendor requested a review update"
		}
		if w.Stage >= models.ReminderEscalationThreshold && a.EscalatedAt == nil {
			updates["escalated_at"] = now
		}
		if w.Stage == len(kitchenHours) {
			updates["priority"] = "urgent"
			title = "Urgent · " + title
		}
		if err := tx.Model(&a).Updates(updates).Error; err != nil {
			return err
		}
		var admins []uuid.UUID
		if err := tx.Model(&models.User{}).Where("role = ?", models.RoleAdmin).Pluck("id", &admins).Error; err != nil {
			return err
		}
		hours := int(now.Sub(a.CreatedAt).Hours())
		for _, admin := range admins {
			n := models.Notification{ID: uuid.New(), UserID: admin, Type: "approval_reminded", Title: title,
				Message: fmt.Sprintf("Waiting %d hours. Open the kitchen approval queue to review.", hours),
				Data: fmt.Sprintf(`{"approvalId":"%s"}`, id)}
			if err := tx.Create(&n).Error; err != nil {
				return err
			}
		}
		return EnqueueEvent(tx, SubjectApprovalReminded, "approval.reminded", a.SubmittedByID, map[string]any{
			"approval_id": id, "type": a.Type, "chef_id": a.ChefID, "title": title,
			"reminder_count": w.Stage, "waiting_hours": hours, "automatic": owner == nil,
			"escalated": w.Stage >= models.ReminderEscalationThreshold,
		})
	})
}
