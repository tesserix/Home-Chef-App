package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/homechef/api/models"
)

type KitchenRewardProgram struct {
	Currency string             `json:"currency"`
	Referral ChefReferralConfig `json:"referral"`
	Loyalty  ChefLoyaltyConfig  `json:"loyalty"`
}

// KitchenRewards never reinterprets a configured cash amount in another currency.
func KitchenRewards(db *gorm.DB, country string) KitchenRewardProgram {
	code := strings.ToUpper(strings.TrimSpace(country))
	program := baseKitchenRewards(db, code)
	if program.Currency == "" {
		return program
	}
	var setting models.PlatformSettings
	err := db.Select("value").Take(&setting, "key = ?", "chef_monthly_referral."+code).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return program
	}
	var offer struct {
		ChefReferralConfig
		Currency string `json:"currency"`
		Staged   bool   `json:"staged"`
	}
	if err != nil || json.Unmarshal([]byte(setting.Value), &offer) != nil || offer.Currency != program.Currency {
		program.Referral = ChefReferralConfig{}
		return program
	}
	if offer.Staged {
		return program
	}
	program.Referral = ChefReferralConfig{}
	if offer.Enabled && offer.QualifyingMonths > 0 && offer.MilestoneOrders > 0 &&
		offer.ReferrerAmount > 0 && offer.RefereeAmount > 0 &&
		offer.MonthlySpendCap >= Round2(offer.ReferrerAmount+offer.RefereeAmount) {
		program.Referral = offer.ChefReferralConfig
	}
	return program
}

// Preserve the original terms for referrals already accepted under a one-time milestone.
func baseKitchenRewards(db *gorm.DB, code string) KitchenRewardProgram {
	currency := KitchenCurrency(db, code)
	program := KitchenRewardProgram{Currency: currency}
	if currency == "" {
		return program
	}
	var setting models.PlatformSettings
	if db.Select("value").Take(&setting, "key = ?", "chef_rewards."+code).Error != nil {
		return program
	}
	var regional struct {
		KitchenRewardProgram
		UseLegacySettings bool `json:"useLegacySettings"`
	}
	if json.Unmarshal([]byte(setting.Value), &regional) != nil || regional.Currency != currency {
		return program
	}
	// Only the market explicitly bound to the existing admin keys uses them.
	if regional.UseLegacySettings {
		program.Referral = GetChefReferralConfig(db)
		program.Loyalty = GetChefLoyaltyConfig(db)
		return program
	}
	r := regional.Referral
	if r.Enabled && r.MilestoneOrders > 0 && r.ReferrerAmount > 0 && r.RefereeAmount > 0 && r.MonthlySpendCap > 0 {
		program.Referral = r
	}
	l := regional.Loyalty
	if l.Enabled && l.EarnRate > 0 && l.RedeemRate > 0 && l.MinConvertPoints > 0 && l.MonthlyConvertCap > 0 {
		program.Loyalty = l
	}
	return program
}

func chefRewardProgram(db *gorm.DB, chefID uuid.UUID) (KitchenRewardProgram, error) {
	return referralProgram(db, chefID, false)
}

func referralProgram(db *gorm.DB, chefID uuid.UUID, legacy bool) (KitchenRewardProgram, error) {
	var chef models.ChefProfile
	if err := db.Select("payout_country").First(&chef, "id = ?", chefID).Error; err != nil {
		return KitchenRewardProgram{}, fmt.Errorf("load kitchen payout country: %w", err)
	}
	if legacy {
		return baseKitchenRewards(db, strings.ToUpper(strings.TrimSpace(chef.PayoutCountry))), nil
	}
	return KitchenRewards(db, chef.PayoutCountry), nil
}
