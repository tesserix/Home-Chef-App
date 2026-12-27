package migrations

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestDocketMigration(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("requires hosted disposable PostgreSQL")
	}
	require.Equal(t, "postgres://postgres@127.0.0.1:5432/homechef_regional_test?sslmode=disable", dsn)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer conn.Close(ctx)
	require.Error(t, ApplyDevelopmentDocket(ctx, conn), "reject other databases and roles")
	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	exec := func(sql string) {
		_, err := tx.Exec(ctx, sql)
		require.NoError(t, err)
	}
	exec("CREATE SCHEMA docket_release_test; SET LOCAL search_path TO docket_release_test")
	exec("CREATE TABLE users (id uuid PRIMARY KEY); CREATE TABLE docket_photos (id uuid)")
	apply := func() error {
		return pgx.BeginFunc(ctx, tx, func(inner pgx.Tx) error { return applyDocket(ctx, inner) })
	}
	require.Error(t, apply(), "partial installation must fail")
	exec("DROP TABLE docket_photos")
	require.NoError(t, apply(), "failed installation rolled back")
	require.NoError(t, apply(), "safe retry")
	exec("UPDATE docket_schema_receipt SET digest = 'unexpected'")
	require.Error(t, apply())
	exec("DROP TABLE docket_schema_receipt")
	require.Error(t, apply(), "untracked installation")
}

func TestProductionDocketGate(t *testing.T) {
	t.Setenv("DOCKET_SCHEMA_RELEASE", "")
	require.NoError(t, ProductionDocket(context.Background(), nil))
	t.Setenv("DOCKET_SCHEMA_RELEASE", "latest")
	require.Error(t, ProductionDocket(context.Background(), nil))
	t.Setenv("DOCKET_SCHEMA_RELEASE", "20261227000001")
	t.Setenv("AWS_REGION", "us-east-1")
	require.Error(t, ProductionDocket(context.Background(), nil))
}

func TestProductionDocketRejectsFixture(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("requires hosted disposable PostgreSQL")
	}
	require.Equal(t, "postgres://postgres@127.0.0.1:5432/homechef_regional_test?sslmode=disable", dsn)
	t.Setenv("DOCKET_SCHEMA_RELEASE", "20261227000001")
	t.Setenv("AWS_REGION", "ap-south-1")
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()
	require.ErrorContains(t, ProductionDocket(context.Background(), db), "unexpected production endpoint")
}
