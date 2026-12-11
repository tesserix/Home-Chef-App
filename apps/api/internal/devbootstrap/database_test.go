package devbootstrap

import (
	"context"
	"github.com/jackc/pgx/v5"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBootstrapIsolatedDatabaseAndIdempotence(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_BOOTSTRAP_TEST_DSN")
	if dsn == "" {
		t.Skip("disposable local Postgres fixture not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid local fixture configuration")
	}
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("could not connect to local fixture")
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE TABLE bootstrap_isolation_marker (id integer)"); err != nil {
		t.Fatal(err)
	}
	// AWS RDS administrators are not PostgreSQL superusers. Exercise the
	// bootstrap with only CREATEDB/CREATEROLE rather than masking owner checks.
	if _, err := admin.Exec(ctx, "CREATE ROLE bootstrap_operator LOGIN CREATEDB CREATEROLE PASSWORD 'local-fixture-only'"); err != nil {
		t.Fatal(err)
	}
	operatorConfig := cfg.Copy()
	operatorConfig.User = "bootstrap_operator"
	operatorConfig.Password = "local-fixture-only"
	operator, err := pgx.ConnectConfig(ctx, operatorConfig)
	if err != nil {
		t.Fatal("could not connect local bootstrap operator")
	}
	defer operator.Close(ctx)
	admin = operator
	cfg = operatorConfig
	password := strings.Repeat("t", 48)
	if err := Apply(ctx, admin, cfg, password); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, admin, cfg, password); err != nil {
		t.Fatalf("bootstrap must not rotate credentials on retry: %v", err)
	}
	if err := Apply(ctx, admin, cfg, strings.Repeat("w", 48)); err == nil {
		t.Fatal("accepted mismatched existing credentials")
	}
	application := cfg.Copy()
	application.User = Role
	application.Password = password
	application.Database = Database
	conn, err := pgx.ConnectConfig(ctx, application)
	if err != nil {
		t.Fatal("application role cannot connect to its own database")
	}
	defer conn.Close(ctx)
	var marker *string
	if err := conn.QueryRow(ctx, "SELECT to_regclass('public.bootstrap_isolation_marker')::text").Scan(&marker); err != nil || marker != nil {
		t.Fatal("application database was not isolated from the administrator database")
	}
	var owner bool
	if err := admin.QueryRow(ctx, "SELECT pg_get_userbyid(datdba)=$1 FROM pg_database WHERE datname=$2", Role, Database).Scan(&owner); err != nil || !owner {
		t.Fatal("unexpected database owner")
	}
	if _, err := conn.Exec(ctx, "GRANT CONNECT ON DATABASE homechef_development TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, admin, cfg, password); err == nil {
		t.Fatal("accepted publicly accessible existing database")
	}
	if _, err := conn.Exec(ctx, "REVOKE ALL ON DATABASE homechef_development FROM PUBLIC"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "ALTER ROLE homechef_app CREATEDB"); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, admin, cfg, password); err == nil {
		t.Fatal("refused to accept an unexpectedly privileged pre-existing application role")
	}
}
func TestPasswordValidationRejectsSQLAndEmptyValues(t *testing.T) {
	for _, password := range []string{"", "short", strings.Repeat("x", 32) + "'; SELECT 1; --"} {
		if err := validatePassword(password); err == nil {
			t.Error("accepted an unsafe application credential")
		}
	}
}
