package database

import (
	"context"
	_ "embed"
	"gorm.io/gorm"
)

//go:embed migrations/runtime/202612120003_scheduling.sql
var schedulingSQL string

func applySchedulingMigrations(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SET LOCAL lock_timeout = '5s'").Error; err != nil {
				return err
			}
			if err := tx.Exec("SET LOCAL statement_timeout = '30s'").Error; err != nil {
				return err
			}
		}
		return tx.Exec(schedulingSQL).Error
	})
}
