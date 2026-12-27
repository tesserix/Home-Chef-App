package handlers

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
)

const (
	draftScope = "onboarding:draft"
	menuScope  = "menu:submit-reviewed"
)

// The authenticated owner grants a single purpose to one versioned plan.
// Queue messages carry only the locator. The current row is authoritative.
func (d *vendorDocket) grant(scope string, duration time.Duration) {
	id, now := uuid.New(), time.Now()
	until := now.Add(duration)
	d.GrantID, d.Scope, d.ExpiresAt = &id, scope, &until
	d.NextAt, d.Attempts = &now, 0
}

func (d *vendorDocket) authorized(scope string, now time.Time) bool {
	return d.GrantID != nil && d.Scope == scope && d.ExpiresAt != nil && now.Before(*d.ExpiresAt) &&
		((scope == draftScope && d.State == "running") || (scope == menuScope && d.State == "delegated"))
}

func (d *vendorDocket) stop() {
	if d.State == "delegated" {
		d.State = "finished"
	} else {
		d.State = "paused"
	}
	d.GrantID, d.Scope, d.ExpiresAt, d.NextAt = nil, "", nil, nil
	d.Revision++
}

func (d *vendorDocket) nextEligible(chef models.ChefProfile) int {
	for n, item := range d.Plan.Items {
		if !item.Submitted && validReview(chef, item.Price, nil) {
			return n
		}
	}
	return -1
}

func (d *vendorDocket) ownerActive(db *gorm.DB) (bool, error) {
	var count int64
	err := db.Model(&models.User{}).
		Where("id = ? AND auth_pool = ? AND is_active AND deactivated_at IS NULL", d.UserID, models.PoolBusiness).
		Count(&count).Error
	return count == 1, err
}

func (d *vendorDocket) cancelWork(tx *gorm.DB, message string) error {
	revision, previous := d.Revision, d.GrantID
	d.stop()
	if err := d.persist(tx, revision, previous, "stopped"); err != nil {
		return err
	}
	return notifyDocket(tx, *d, message)
}

func (d *vendorDocket) submissionSummary() string {
	for _, item := range d.Plan.Items {
		if !item.Submitted {
			return "Check Menu to explain any premium prices. Fe3dr cannot acknowledge them for you."
		}
	}
	return "All your dishes have been sent for approval. You can track them in Menu."
}

// Waiting for a kitchen review should not consume retries or model calls.
func (d *vendorDocket) waitForVerification(tx *gorm.DB) (bool, error) {
	var chef models.ChefProfile
	result := tx.Where("user_id = ? AND is_verified AND is_active", d.UserID).Limit(1).Find(&chef)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 || chef.IsTestMode() {
		next := time.Now().Add(5 * time.Minute)
		d.NextAt = &next
		return true, tx.Save(d).Error
	}
	if !strings.EqualFold(services.CurrencyForCountry(chef.PayoutCountry), d.Plan.Currency) {
		return true, d.cancelWork(tx, "The verified market differs from the draft. Check your prices in Menu.")
	}
	if d.nextEligible(chef) < 0 {
		return true, d.cancelWork(tx, d.submissionSummary())
	}
	return false, nil
}

// Change authority and its receipt in the same transaction. A revision check
// fences an in-flight worker even if it already holds the photo bytes.
func (d *vendorDocket) persist(tx *gorm.DB, revision int64, previous *uuid.UUID, outcome string) error {
	result := tx.Model(d).Where("revision = ?", revision).
		Select("Plan", "State", "NextAt", "Revision", "Attempts", "UpdatedAt", "GrantID", "Scope", "ExpiresAt").Updates(d)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errDocket
	}
	if previous == nil && d.GrantID != nil {
		return tx.Exec(`INSERT INTO docket_grants (id, docket_id, scope, revision, expires_at)
			VALUES (?, ?, ?, ?, ?)`, *d.GrantID, d.ID, d.Scope, d.Revision, d.ExpiresAt).Error
	}
	if previous != nil && d.GrantID == nil {
		return tx.Exec(`UPDATE docket_grants SET ended_at = now(), outcome = ?
			WHERE id = ? AND docket_id = ? AND ended_at IS NULL`, outcome, *previous, d.ID).Error
	}
	return nil
}
