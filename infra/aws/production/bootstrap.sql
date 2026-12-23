\set ON_ERROR_STOP on
SET lock_timeout = '5s';
SET statement_timeout = '60s';
DO $$
BEGIN
  IF current_database() <> 'postgres' THEN
    RAISE EXCEPTION 'Connect to postgres for initial setup';
  END IF;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'fe3dr_app') OR
     EXISTS (SELECT 1 FROM pg_database WHERE datname = 'fe3dr_production') THEN
    IF NOT EXISTS (
      SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba
      WHERE d.datname = 'fe3dr_production' AND r.rolname = 'fe3dr_app'
        AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
        AND r.rolconnlimit = 6 AND NOT has_database_privilege('public', d.datname, 'CONNECT')
        AND NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE member = r.oid)
    ) THEN
      RAISE EXCEPTION 'Unexpected existing role or database, refusing to modify it';
    END IF;
  END IF;
END $$;
SELECT NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'fe3dr_production') AS fresh \gset
\if :fresh
CREATE ROLE fe3dr_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 6;
GRANT fe3dr_app TO CURRENT_USER WITH INHERIT FALSE, SET TRUE;
CREATE DATABASE fe3dr_production OWNER fe3dr_app TEMPLATE template0 ENCODING 'UTF8' ALLOW_CONNECTIONS false;
SET ROLE fe3dr_app;
REVOKE ALL ON DATABASE fe3dr_production FROM PUBLIC;
ALTER DATABASE fe3dr_production ALLOW_CONNECTIONS true;
RESET ROLE;
GRANT fe3dr_app TO CURRENT_USER WITH SET FALSE;
\endif
