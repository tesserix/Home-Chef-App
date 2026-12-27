package services

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/homechef/api/models"
)

type referralMonthProgress struct {
	completed int
	current   int64
}

// Recompute from the order ledger so refunds and disputes are considered at
// vesting. Only a closed calendar month can advance the streak.
func referralMonths(db *gorm.DB, ref models.ChefReferral, currency string, now time.Time) (referralMonthProgress, error) {
	var progress referralMonthProgress
	var kitchen models.ChefProfile
	if err := db.Select("timezone", "payout_country").First(&kitchen, "id = ?", ref.RefereeChefID).Error; err != nil {
		return progress, err
	}
	loc := KitchenLocation(&kitchen)
	var deliveries []time.Time
	err := db.Model(&models.Order{}).
		Where("chef_id = ? AND currency = ? AND status = ? AND payment_status = ?",
			ref.RefereeChefID, currency, models.OrderStatusDelivered, models.PaymentCompleted).
		Where("mode = ? AND test_session_id IS NULL AND cloned_from_id IS NULL", models.ChefModeLive).
		Where("created_at >= ? AND delivered_at >= created_at AND delivered_at < ?", ref.CreatedAt.UTC(), now.UTC()).
		Where("customer_id NOT IN ?", []uuid.UUID{uuid.Nil, ref.ReferrerUserID, ref.RefereeUserID}).
		Where("subtotal > 0 AND total > 0 AND refunded_at IS NULL AND COALESCE(refund_amount,0) = 0").
		Where("COALESCE(wallet_refunded,0) = 0 AND COALESCE(loyalty_refunded,0) = 0").
		Where("payout_hold_status IN ?", []string{"", string(models.PayoutHoldReleaseEligible), string(models.PayoutHoldReleased)}).
		Where("NOT EXISTS (SELECT 1 FROM order_issues i WHERE i.order_id = orders.id AND i.status <> ?)", models.IssueRejected).
		Pluck("delivered_at", &deliveries).Error
	if err != nil {
		return progress, err
	}
	month := func(t time.Time) int {
		y, m, _ := t.In(loc).Date()
		return y*12 + int(m)
	}
	counts := make(map[int]int64)
	for _, delivery := range deliveries {
		counts[month(delivery)]++
	}
	current := month(now)
	progress.current = counts[current]
	for m := month(ref.CreatedAt); m < current; m++ {
		if counts[m] < int64(ref.MilestoneOrders) {
			progress.completed = 0
			continue
		}
		progress.completed++
		if progress.completed == ref.QualifyingMonths {
			break
		}
	}
	return progress, nil
}

// Daily review also retries qualified referrals deferred by the monthly cap.
func reviewMonthlyReferrals(db *gorm.DB, now time.Time) error {
	var refs []models.ChefReferral
	var failures error
	result := db.Where("status = ? AND qualifying_months > 0", models.ChefReferralPending).
		FindInBatches(&refs, 100, func(_ *gorm.DB, _ int) error {
			for _, ref := range refs {
				if err := grantChefReferral(db, ref, now); err != nil {
					failures = errors.Join(failures, fmt.Errorf("referral %s: %w", ref.ID, err))
				}
			}
			return nil
		})
	return errors.Join(result.Error, failures)
}
