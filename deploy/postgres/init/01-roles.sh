#!/bin/sh
# Runs once on first initialisation of the data directory (docker-entrypoint-initdb.d).
# Creates the least-privilege application role. hrms_app is NOT the owner and has no
# BYPASSRLS, so every row-level-security policy applies to it. Object grants are made
# explicitly by each migration.
set -eu
psql -v ON_ERROR_STOP=1 -v app_pw="$HRMS_APP_DB_PASSWORD" --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'EOSQL'
CREATE ROLE hrms_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD :'app_pw';
GRANT CONNECT ON DATABASE hrms TO hrms_app;
EOSQL
