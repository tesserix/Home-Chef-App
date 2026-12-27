package migrations

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

//go:embed 20261227000001_vendor_dockets.up.sql
var docketSQL string

// ApplyDevelopmentDocket is called only by the standalone development task.
func ApplyDevelopmentDocket(ctx context.Context, conn *pgx.Conn) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var development bool
		if err := tx.QueryRow(ctx, "SELECT current_database() = 'homechef_development' AND current_user = 'homechef_app'").Scan(&development); err != nil {
			return err
		}
		if !development {
			return errors.New("unexpected database or role")
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO public"); err != nil {
			return err
		}
		return applyDocket(ctx, tx)
	})
}

func applyDocket(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s';
		SELECT pg_advisory_xact_lock(20261227000001);
		CREATE TABLE IF NOT EXISTS docket_schema_receipt (
			version bigint PRIMARY KEY, digest text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(docketSQL)))
	var recorded string
	err := tx.QueryRow(ctx, "SELECT digest FROM docket_schema_receipt WHERE version = 20261227000001").Scan(&recorded)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// The embedded SQL deliberately fails on any existing object.
		if _, err := tx.Exec(ctx, docketSQL); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO docket_schema_receipt(version, digest) VALUES (20261227000001, $1)", digest)
		return err
	case err != nil:
		return err
	case recorded != digest:
		return errors.New("docket migration checksum mismatch")
	}
	_, err = tx.Exec(ctx, `SELECT 'vendor_dockets'::regclass, 'docket_photos'::regclass, 'docket_grants'::regclass,
		'vendor_dockets_due'::regclass, 'docket_photos_owner'::regclass, 'docket_grants_owner'::regclass`)
	return err
}
