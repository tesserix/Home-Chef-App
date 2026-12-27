package database

import (
	_ "embed"

	"gorm.io/gorm"
)

//go:embed migrations/runtime/202612280001_kitchen_rewards.sql
var kitchenRewardSettingsSQL string

// SeedKitchenRewards installs missing market settings without replacing live terms.
func SeedKitchenRewards(db *gorm.DB) error {
	return db.Exec(kitchenRewardSettingsSQL).Error
}
