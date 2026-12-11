package database

import (
	"context"
	"embed"
	"fmt"

	"gorm.io/gorm"
)

//go:embed migrations/*.sql
var regionalLocationMigrations embed.FS

// ApplyRegionalLocationMigrations persists regional reference data on fresh and upgraded databases.
func ApplyRegionalLocationMigrations(ctx context.Context, db *gorm.DB) error {
	files, err := regionalLocationMigrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read regional migrations: %w", err)
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SET LOCAL lock_timeout = '5s'").Error; err != nil {
				return err
			}
			if err := tx.Exec("SET LOCAL statement_timeout = '30s'").Error; err != nil {
				return err
			}
		}
		for _, file := range files {
			sql, err := regionalLocationMigrations.ReadFile("migrations/" + file.Name())
			if err != nil {
				return fmt.Errorf("read %s: %w", file.Name(), err)
			}
			if err := tx.Exec(string(sql)).Error; err != nil {
				return fmt.Errorf("apply %s: %w", file.Name(), err)
			}
		}
		return nil
	})
}
