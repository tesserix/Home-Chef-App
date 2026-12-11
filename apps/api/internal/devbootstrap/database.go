// Package devbootstrap owns the initial, isolated HomeChef development database.
// It never migrates or changes another product's logical database.
package devbootstrap

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
)

const Database = "homechef_development"
const Role = "homechef_app"

var passwordPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

func validatePassword(password string) error {
	if !passwordPattern.MatchString(password) {
		return errors.New("application password must be a 32–128 character URL-safe generated value")
	}
	return nil
}

// Apply creates only the named database and unprivileged application role. An
// existing role is never altered or rotated, and a retry verifies its identity
// and credentials before accepting the already-created database.
func Apply(ctx context.Context, admin *pgx.Conn, adminConfig *pgx.ConnConfig, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	var roleExists, databaseExists bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1), EXISTS(SELECT 1 FROM pg_database WHERE datname=$2)", Role, Database).Scan(&roleExists, &databaseExists); err != nil {
		return errors.New("could not inspect development database metadata")
	}
	if roleExists || databaseExists {
		if !roleExists || !databaseExists {
			return errors.New("partial or pre-existing database state; refusing to rotate or replace anything")
		}
		var owner, safe bool
		if err := admin.QueryRow(ctx, "SELECT pg_get_userbyid(datdba)=$1 FROM pg_database WHERE datname=$2", Role, Database).Scan(&owner); err != nil || !owner {
			return errors.New("existing development database has an unexpected owner")
		}
		if err := admin.QueryRow(ctx, "SELECT rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls) AND NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE member=pg_roles.oid) FROM pg_roles WHERE rolname=$1", Role).Scan(&safe); err != nil || !safe {
			return errors.New("existing application role has unexpected privileges")
		}
		var publicAccess bool
		if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database d CROSS JOIN LATERAL aclexplode(COALESCE(d.datacl, acldefault('d', d.datdba))) acl WHERE d.datname=$1 AND acl.grantee=0)", Database).Scan(&publicAccess); err != nil || publicAccess {
			return errors.New("existing development database grants unexpected public access")
		}
		cfg := adminConfig.Copy()
		cfg.User = Role
		cfg.Password = password
		cfg.Database = Database
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			return errors.New("existing application credentials do not match; refusing credential rotation")
		}
		return conn.Close(ctx)
	}
	// Role and database names are constants. The generated password is validated
	// before interpolation because PostgreSQL utility commands cannot bind it.
	if _, err := admin.Exec(ctx, "CREATE ROLE "+pgx.Identifier{Role}.Sanitize()+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+password+"'"); err != nil {
		return errors.New("could not create the development-only application role")
	}
	// RDS administrators have CREATEDB/CREATEROLE without PostgreSQL
	// superuser. Permit SET ROLE only while assigning the new database owner.
	adminRole := pgx.Identifier{adminConfig.User}.Sanitize()
	appRole := pgx.Identifier{Role}.Sanitize()
	if _, err := admin.Exec(ctx, "GRANT "+appRole+" TO "+adminRole+" WITH INHERIT FALSE, SET TRUE"); err != nil {
		return fmt.Errorf("prepare application database ownership: %w", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{Database}.Sanitize()+" OWNER "+pgx.Identifier{Role}.Sanitize()+" TEMPLATE template0 ENCODING 'UTF8'"); err != nil {
		return errors.New("application role created but database creation failed; inspect metadata before retrying")
	}
	if _, err := admin.Exec(ctx, "GRANT "+appRole+" TO "+adminRole+" WITH SET FALSE"); err != nil {
		return errors.New("could not finish temporary ownership delegation")
	}
	applicationConfig := adminConfig.Copy()
	applicationConfig.User = Role
	applicationConfig.Password = password
	applicationConfig.Database = Database
	application, err := pgx.ConnectConfig(ctx, applicationConfig)
	if err != nil {
		return errors.New("could not verify the new application database connection")
	}
	defer application.Close(ctx)
	if _, err := application.Exec(ctx, "REVOKE ALL ON DATABASE "+pgx.Identifier{Database}.Sanitize()+" FROM PUBLIC"); err != nil {
		return errors.New("could not isolate development database connections")
	}
	return nil
}
