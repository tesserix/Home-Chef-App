package migrations

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// ProductionDocket runs only in an explicitly approved API revision. Validate
// the live pool connection, including TLS, before issuing any DDL.
func ProductionDocket(parent context.Context, pool *sql.DB) error {
	version := os.Getenv("DOCKET_SCHEMA_RELEASE")
	if version == "" {
		return nil
	}
	if version != "20261227000001" || os.Getenv("AWS_REGION") != "ap-south-1" {
		return errors.New("unexpected docket release")
	}
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driver any) error {
		raw, ok := driver.(*stdlib.Conn)
		if !ok {
			return errors.New("pgx connection required")
		}
		db := raw.Conn()
		cfg := db.Config()
		if cfg.Host != "prod-postgres.cp20a0gocbpb.ap-south-1.rds.amazonaws.com" || cfg.Port != 5432 ||
			cfg.TLSConfig == nil || cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.ServerName != cfg.Host {
			return errors.New("unexpected production endpoint")
		}
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			var valid bool
			if err := tx.QueryRow(ctx, "SELECT current_database() = 'fe3dr_production' AND current_user = 'fe3dr_app'").Scan(&valid); err != nil {
				return err
			}
			if !valid {
				return errors.New("unexpected production database or role")
			}
			if _, err := tx.Exec(ctx, "SET LOCAL search_path TO public"); err != nil {
				return err
			}
			return applyDocket(ctx, tx)
		})
	})
}
