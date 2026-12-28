package services

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/models"
)

// chef_referral.go — chef-refers-chef program. Codes come from the shared
// referral_codes table (GetOrCreateReferralCode — same minting as the customer
// program). Both rewards are CASH: raised as pending ChefBonus rows when the
// referee kitchen hits the delivered-orders milestone, then added onto each
// chef's next weekly settlement by ApplyChefBonusesToStatement.

// ChefReferralConfig is the admin-tunable program config, stored as
// PlatformSettings `chef_referral.*` keys.
type ChefReferralConfig struct {
	Enabled bool `json:"enabled"`
	// Rewards are in the recipient’s currency — chefs are paid cash through settlement, not points.
	ReferrerAmount float64 `json:"referrerAmount"`
	RefereeAmount  float64 `json:"refereeAmount"`
	// MilestoneOrders is how many delivered orders the referee kitchen must
	// complete before both rewards vest.
	MilestoneOrders  int `json:"milestoneOrders"`
	QualifyingMonths int `json:"qualifyingMonths"`
	// MonthlySpendCap bounds referral bonuses raised per calendar month;
	// referrals past the cap stay pending and vest in a later month's re-check.
	MonthlySpendCap float64 `json:"monthlySpendCap"`
}

// GetChefReferralConfig reads the seeded India programme settings.
func GetChefReferralConfig(db *gorm.DB) ChefReferralConfig {
	var cfg ChefReferralConfig
	var settings []models.PlatformSettings
	db.Where("key LIKE ?", "chef_referral.%").Find(&settings)
	for _, s := range settings {
		switch s.Key {
		case "chef_referral.enabled":
			cfg.Enabled = s.Value == "true" || s.Value == "1"
		case "chef_referral.referrer_amount":
			if v, err := strconv.ParseFloat(s.Value, 64); err == nil {
				cfg.ReferrerAmount = v
			}
		case "chef_referral.referee_amount":
			if v, err := strconv.ParseFloat(s.Value, 64); err == nil {
				cfg.RefereeAmount = v
			}
		case "chef_referral.milestone_orders":
			if v, err := strconv.Atoi(s.Value); err == nil && v > 0 {
				cfg.MilestoneOrders = v
			}
		case "chef_referral.monthly_spend_cap":
			if v, err := strconv.ParseFloat(s.Value, 64); err == nil {
				cfg.MonthlySpendCap = v
			}
		}
	}
	return cfg
}

// ChefReferralLink is the shareable vendor-onboarding link for a code.
func ChefReferralLink(code string) string {
	return "https://vendors.fe3dr.com/onboarding?ref=" + code
}

var (
	ErrChefReferralNotAChef      = errors.New("that referral code doesn't belong to an active kitchen")
	ErrChefReferralSelf          = errors.New("you can't use your own referral code")
	ErrChefReferralAlreadyUsed   = errors.New("this kitchen was already referred")
	ErrChefReferralNotNewKitchen = errors.New("referral codes are for new kitchens only")
)

// AcceptChefReferralInput carries a redemption made during kitchen onboarding.
type AcceptChefReferralInput struct {
	RefereeChefID uuid.UUID
	RefereeUserID uuid.UUID
	Code          string
}

// ResolveChefReferrer validates a code for the chef program and returns the
// referrer's chef profile. Used both to pre-validate during onboarding (before
// the profile exists) and inside AcceptChefReferral.
func ResolveChefReferrer(db *gorm.DB, code string) (*models.ChefProfile, error) {
	code = NormalizeReferralCode(code)
	if code == "" {
		return nil, ErrReferralCodeInvalid
	}
	var rc models.ReferralCode
	if err := db.Where("code = ?", code).First(&rc).Error; err != nil {
		return nil, ErrReferralCodeInvalid
	}
	// The code must belong to a verified, active kitchen — a customer's code
	// can't recruit chefs.
	var referrer models.ChefProfile
	if err := db.Where("user_id = ? AND is_verified = ? AND is_active = ?", rc.UserID, true, true).
		First(&referrer).Error; err != nil {
		return nil, ErrChefReferralNotAChef
	}
	return &referrer, nil
}

// AcceptChefReferral records that a new kitchen onboarded with an existing
// chef's code. Guards: code belongs to a verified kitchen, not self, referee
// kitchen not already referred, referee has no delivered orders yet.
// Re-submitting the same code is idempotent.
func AcceptChefReferral(db *gorm.DB, in AcceptChefReferralInput) (*models.ChefReferral, error) {
	code := NormalizeReferralCode(in.Code)
	referrer, err := ResolveChefReferrer(db, code)
	if err != nil {
		return nil, err
	}
	if referrer.UserID == in.RefereeUserID {
		return nil, ErrChefReferralSelf
	}

	var existing models.ChefReferral
	if err := db.Where("referee_chef_id = ?", in.RefereeChefID).First(&existing).Error; err == nil {
		if existing.Code == code {
			return &existing, nil // idempotent re-accept
		}
		return nil, ErrChefReferralAlreadyUsed
	}

	// New-kitchen guard: a kitchen that already delivered orders isn't "new".
	var delivered int64
	if err := db.Model(&models.Order{}).
		Where("chef_id = ? AND status = ?", in.RefereeChefID, models.OrderStatusDelivered).
		Where("COALESCE(mode, ?) = ? AND test_session_id IS NULL AND cloned_from_id IS NULL", models.ChefModeLive, models.ChefModeLive).
		Count(&delivered).Error; err != nil {
		return nil, err
	}
	if delivered > 0 {
		return nil, ErrChefReferralNotNewKitchen
	}

	referrerProgram := KitchenRewards(db, referrer.PayoutCountry)
	cfg := referrerProgram.Referral
	if !cfg.Enabled {
		return nil, ErrReferralCodeInvalid
	}
	other, err := chefRewardProgram(db, in.RefereeChefID)
	if err != nil {
		return nil, err
	}
	if !other.Referral.Enabled || other.Referral.QualifyingMonths != cfg.QualifyingMonths ||
		(cfg.QualifyingMonths > 0 && other.Currency != referrerProgram.Currency) {
		return nil, ErrReferralCodeInvalid
	}
	ref := models.ChefReferral{
		ReferrerChefID:   referrer.ID,
		ReferrerUserID:   referrer.UserID,
		RefereeChefID:    in.RefereeChefID,
		RefereeUserID:    in.RefereeUserID,
		Code:             code,
		Status:           models.ChefReferralPending,
		MilestoneOrders:  cfg.MilestoneOrders,
		QualifyingMonths: cfg.QualifyingMonths,
	}
	if err := db.Create(&ref).Error; err != nil {
		return nil, err
	}
	return &ref, nil
}

// chefReferralSpendThisMonth sums referral bonuses raised since the start of
// the current (UTC) month — the figure the monthly cap is checked against.
func chefReferralSpendThisMonth(db *gorm.DB, currency string, now time.Time) (float64, error) {
	now = now.UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	var total float64
	err := db.Model(&models.ChefBonus{}).
		Where("currency = ? AND kind IN ? AND status <> ? AND created_at >= ?", currency,
			[]models.ChefBonusKind{models.ChefBonusReferralReferrer, models.ChefBonusReferralReferee},
			models.ChefBonusVoided, monthStart).
		Select("COALESCE(SUM(amount), 0)").Scan(&total).Error
	return total, err
}

// MaybeGrantChefReferralReward vests both referral rewards once the referee
// kitchen has completed its milestone of delivered orders. Called from every
// delivered transition; cheap no-op when the chef wasn't referred. Idempotent:
// the ChefBonus unique SourceKey makes re-runs no-ops, and the referral status
// flip is guarded on `pending`.
func MaybeGrantChefReferralReward(db *gorm.DB, chefID uuid.UUID) {
	var ref models.ChefReferral
	if err := db.Where("referee_chef_id = ? AND status = ?", chefID, models.ChefReferralPending).
		First(&ref).Error; err != nil {
		return // not a referred kitchen (or already rewarded/rejected)
	}

	// Monthly offers are reviewed after the local month closes. A delivery
	// event must never take the legacy lifetime-count shortcut.
	if ref.QualifyingMonths != 0 {
		return
	}
	if err := grantChefReferral(db, ref, time.Now()); err != nil {
		log.Printf("chef referral %s: %v", ref.ID, err)
	}
}

func grantChefReferral(db *gorm.DB, ref models.ChefReferral, now time.Time) error {
	var referrer, referee KitchenRewardProgram
	var awarded bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var current models.ChefReferral
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", ref.ID).Error; err != nil {
			return err
		}
		if current.Status != models.ChefReferralPending {
			return nil
		}
		ref = current
		var err error
		referrer, err = referralProgram(tx, ref.ReferrerChefID, ref.QualifyingMonths == 0)
		if err != nil || !referrer.Referral.Enabled {
			return err
		}
		referee, err = referralProgram(tx, ref.RefereeChefID, ref.QualifyingMonths == 0)
		if err != nil || !referee.Referral.Enabled {
			return err
		}
		if ref.QualifyingMonths > 0 {
			if referrer.Currency != referee.Currency || referrer.Referral.QualifyingMonths <= 0 || referee.Referral.QualifyingMonths <= 0 {
				return nil
			}
			progress, err := referralMonths(tx, ref, referee.Currency, now)
			if err != nil || progress.completed < ref.QualifyingMonths {
				return err
			}
		} else {
			var delivered int64
			err := tx.Model(&models.Order{}).Where("chef_id = ? AND status = ?", ref.RefereeChefID, models.OrderStatusDelivered).Count(&delivered).Error
			if err != nil || delivered < int64(ref.MilestoneOrders) {
				return err
			}
		}

		// Concurrent grants share a currency budget. Lock in a fixed order
		// before summing so two pairs cannot both spend the last slot.
		var markets []models.Country
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("currency_code IN ?", []string{referrer.Currency, referee.Currency}).Order("code").Find(&markets).Error; err != nil {
			return err
		}
		a, b := referrer.Referral.ReferrerAmount, referee.Referral.RefereeAmount
		grant := a
		if referrer.Currency == referee.Currency {
			grant = Round2(a + b)
		} else if limit := referee.Referral.MonthlySpendCap; limit > 0 {
			spent, err := chefReferralSpendThisMonth(tx, referee.Currency, now)
			if err != nil || Round2(spent+b) > limit {
				return err
			}
		}
		if limit := referrer.Referral.MonthlySpendCap; limit > 0 {
			spent, err := chefReferralSpendThisMonth(tx, referrer.Currency, now)
			if err != nil || Round2(spent+grant) > limit {
				return err
			}
		}
		if a > 0 {
			if err := raiseChefBonusInCurrency(tx, referrer.Currency, ref.ReferrerChefID, ref.ReferrerUserID,
				models.ChefBonusReferralReferrer, "chefref-referrer:"+ref.ID.String(), a, &ref.ID, "Referral reward — kitchen qualified"); err != nil {
				return err
			}
		}
		if b > 0 {
			if err := raiseChefBonusInCurrency(tx, referee.Currency, ref.RefereeChefID, ref.RefereeUserID,
				models.ChefBonusReferralReferee, "chefref-referee:"+ref.ID.String(), b, &ref.ID, "Welcome bonus — kitchen qualified"); err != nil {
				return err
			}
		}
		result := tx.Model(&models.ChefReferral{}).Where("id = ? AND status = ?", ref.ID, models.ChefReferralPending).
			Updates(map[string]any{"status": models.ChefReferralRewarded, "referrer_amount": a, "referee_amount": b, "rewarded_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("referral changed during qualification")
		}
		awarded = true
		return nil
	})
	if err != nil || !awarded {
		return err
	}
	notify := func(user uuid.UUID, title, currency string, amount float64) {
		if amount <= 0 {
			return
		}
		if err := SendPushNotification(user, title, fmt.Sprintf("You earned %s %.2f. See Rewards for details.", currency, amount),
			map[string]string{"type": "chef_referral_reward", "deeplink": "homechef-vendor:///referral"}); err != nil {
			log.Printf("chef referral: push failed: %v", err)
		}
	}
	notify(ref.ReferrerUserID, "Referral reward earned", referrer.Currency, referrer.Referral.ReferrerAmount)
	notify(ref.RefereeUserID, "Milestone bonus earned", referee.Currency, referee.Referral.RefereeAmount)
	return nil
}

// raiseChefBonus inserts a pending settlement credit, treating a SourceKey
// uniqueness collision as success (already raised).
func raiseChefBonus(db *gorm.DB, chefID, userID uuid.UUID, kind models.ChefBonusKind,
	sourceKey string, amount float64, referralID *uuid.UUID, reason string) error {
	return raiseChefBonusInCurrency(db, EarningsCurrency, chefID, userID, kind, sourceKey, amount, referralID, reason)
}

func raiseChefBonusInCurrency(db *gorm.DB, currency string, chefID, userID uuid.UUID, kind models.ChefBonusKind,
	sourceKey string, amount float64, referralID *uuid.UUID, reason string) error {
	bonus := models.ChefBonus{
		ChefID:     chefID,
		UserID:     userID,
		Kind:       kind,
		Status:     models.ChefBonusPending,
		SourceKey:  sourceKey,
		ReferralID: referralID,
		Currency:   currency,
		Amount:     Round2(amount),
		Reason:     reason,
	}
	if err := db.Create(&bonus).Error; err != nil {
		var existing models.ChefBonus
		if e := db.Where("source_key = ?", sourceKey).First(&existing).Error; e == nil {
			return nil // already raised by an earlier run
		}
		return err
	}
	return nil
}

// ApplyChefBonusesToStatement adds pending bonuses in the statement currency for the
// chef onto its net payout — the credit mirror of ApplyChefPenaltiesToStatement.
// Claim-guarded on `pending` so concurrent statement runs credit each bonus at
// most once. Returns the total credited.
func ApplyChefBonusesToStatement(db *gorm.DB, stmt *models.WeeklyStatement) (float64, error) {
	var credited float64
	err := db.Transaction(func(tx *gorm.DB) error {
		var pending []models.ChefBonus
		if err := tx.Where("chef_id = ? AND status = ? AND currency = ?", stmt.ChefID, models.ChefBonusPending, stmt.Currency).
			Find(&pending).Error; err != nil {
			return err
		}
		if len(pending) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, 0, len(pending))
		var total float64
		for i := range pending {
			ids = append(ids, pending[i].ID)
			total += pending[i].Amount
		}
		total = Round2(total)
		now := time.Now().UTC()
		res := tx.Model(&models.ChefBonus{}).
			Where("id IN ? AND status = ?", ids, models.ChefBonusPending).
			Updates(map[string]any{
				"status": models.ChefBonusCredited, "credited_statement_id": stmt.ID, "credited_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil // a concurrent run took them all
		}
		if res.RowsAffected != int64(len(ids)) {
			// Partially lost the race — recount exactly what THIS statement claimed.
			var claimed []models.ChefBonus
			if err := tx.Where("credited_statement_id = ?", stmt.ID).Find(&claimed).Error; err != nil {
				return err
			}
			total = 0
			for i := range claimed {
				total += claimed[i].Amount
			}
			total = Round2(total)
		}
		net := Round2(stmt.NetPayout + total)
		if err := tx.Model(&models.WeeklyStatement{}).Where("id = ?", stmt.ID).
			Updates(map[string]any{"bonus_additions": total, "net_payout": net}).Error; err != nil {
			return err
		}
		stmt.BonusAdditions = total
		stmt.NetPayout = net
		credited = total
		return nil
	})
	return credited, err
}

// ChefReferralProgress is one row of the vendor "Refer a chef" screen.
type ChefReferralProgress struct {
	KitchenName      string     `json:"kitchenName"`
	Status           string     `json:"status"`
	DeliveredOrders  int64      `json:"deliveredOrders"`
	MilestoneOrders  int        `json:"milestoneOrders"`
	QualifyingMonths int        `json:"qualifyingMonths"`
	CompletedMonths  int        `json:"completedMonths"`
	Reward           float64    `json:"reward"`
	Currency         string     `json:"currency,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	RewardedAt       *time.Time `json:"rewardedAt,omitempty"`
}

// GetChefReferralProgress lists a referrer's referrals with live milestone
// progress for the pending ones.
func GetChefReferralProgress(db *gorm.DB, referrerChefID uuid.UUID) []ChefReferralProgress {
	var refs []models.ChefReferral
	db.Where("referrer_chef_id = ?", referrerChefID).Order("created_at DESC").Find(&refs)
	// A prior award retains its original currency if the kitchen moves.
	var bonuses []models.ChefBonus
	db.Select("referral_id", "currency").Where("chef_id = ? AND kind = ?", referrerChefID, models.ChefBonusReferralReferrer).Find(&bonuses)
	currencies := make(map[uuid.UUID]string, len(bonuses))
	for _, bonus := range bonuses {
		if bonus.ReferralID != nil {
			currencies[*bonus.ReferralID] = bonus.Currency
		}
	}
	out := make([]ChefReferralProgress, 0, len(refs))
	for _, r := range refs {
		row := ChefReferralProgress{
			Status:           string(r.Status),
			MilestoneOrders:  r.MilestoneOrders,
			QualifyingMonths: r.QualifyingMonths,
			Reward:           r.ReferrerAmount,
			Currency:         currencies[r.ID],
			CreatedAt:        r.CreatedAt,
			RewardedAt:       r.RewardedAt,
		}
		var chef models.ChefProfile
		if err := db.Select("business_name").First(&chef, "id = ?", r.RefereeChefID).Error; err == nil {
			row.KitchenName = chef.BusinessName
		}
		if r.Status == models.ChefReferralPending && r.QualifyingMonths > 0 {
			program, err := chefRewardProgram(db, r.RefereeChefID)
			if err == nil {
				progress, err := referralMonths(db, r, program.Currency, time.Now())
				if err == nil {
					row.DeliveredOrders = progress.current
					row.CompletedMonths = progress.completed
				}
			}
		} else if r.Status == models.ChefReferralPending {
			db.Model(&models.Order{}).
				Where("chef_id = ? AND status = ?", r.RefereeChefID, models.OrderStatusDelivered).
				Count(&row.DeliveredOrders)
		} else {
			row.DeliveredOrders = int64(r.MilestoneOrders)
		}
		out = append(out, row)
	}
	return out
}
