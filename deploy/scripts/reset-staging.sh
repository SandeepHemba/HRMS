#!/usr/bin/env bash
# Reset a STAGING / UAT stack to a clean slate for fresh client onboarding.
#   deploy/scripts/reset-staging.sh --confirm-reset [--dry-run]
# Removes every tenant (dev / E2E / demo companies such as BETATE449, ACMEFA299, ZENITH807 ...) with all their
# rows and MinIO objects, re-runs every service migration on an empty schema, flushes Redis (sessions, rate
# limits, reset codes) and restarts the services. Identity then bootstraps the single PLATFORM_ADMIN from
# BOOTSTRAP_PLATFORM_ADMIN_EMAIL / _PASSWORD / _NAME, so the only account left is that platform administrator.
# Idempotent: running it again produces the same end state.
# Safety: requires --confirm-reset, refuses when APP_ENV=production or the production compose overlay is active.
# Env: COMPOSE_FILES (default: docker-compose.yml). Reads single keys from deploy/.env (never sources it).
set -euo pipefail
export MSYS_NO_PATHCONV=1   # Git Bash on Windows must not rewrite container paths such as /bin/sh; no-op on Linux

CONFIRM=0; DRY=0
for a in "$@"; do case "$a" in --confirm-reset) CONFIRM=1;; --dry-run) DRY=1;; *) echo "unknown option $a" >&2; exit 2;; esac; done

DEPLOY_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DEPLOY_DIR"
envget() { local v="${!1:-}"; if [ -z "$v" ] && [ -f .env ]; then v="$(grep -E "^$1=" .env | tail -n1 | cut -d= -f2- | sed -e 's/^"//' -e 's/"$//')"; fi; printf '%s' "$v"; }
for k in APP_ENV SITE_DOMAIN POSTGRES_DB POSTGRES_OWNER_USER MINIO_BUCKET MINIO_ROOT_USER MINIO_ROOT_PASSWORD REDIS_PASSWORD BOOTSTRAP_PLATFORM_ADMIN_EMAIL BOOTSTRAP_PLATFORM_ADMIN_PASSWORD; do export "$k=$(envget $k)"; done
DB="${POSTGRES_DB:-hrms}"; OWNER="${POSTGRES_OWNER_USER:-hrms_owner}"; BUCKET="${MINIO_BUCKET:-hrms}"
COMPOSE_FILES="${COMPOSE_FILES:--f docker-compose.yml}"
# shellcheck disable=SC2086
DC="docker compose $COMPOSE_FILES"

# ---- guards ---------------------------------------------------------------------------------------------------
[ "$CONFIRM" -eq 1 ] || { echo "refusing to run: this DELETES ALL TENANT DATA. Re-run with --confirm-reset (and --dry-run to preview)." >&2; exit 1; }
if [ "${APP_ENV:-development}" = "production" ] || printf '%s' "$COMPOSE_FILES" | grep -q "docker-compose.prod.yml"; then
  echo "refusing to run: APP_ENV=production / production compose overlay detected. Staging only." >&2; exit 1
fi
[ -n "${BOOTSTRAP_PLATFORM_ADMIN_EMAIL:-}" ] && [ -n "${BOOTSTRAP_PLATFORM_ADMIN_PASSWORD:-}" ] || \
  { echo "refusing to run: BOOTSTRAP_PLATFORM_ADMIN_EMAIL / _PASSWORD must be set so a PLATFORM_ADMIN exists after the reset." >&2; exit 1; }

psql_q() { $DC exec -T postgres psql -U "$OWNER" -d "$DB" -v ON_ERROR_STOP=1 -tA "$@"; }
mc_run() {
  local net; net="$($DC ps -q minio | head -n1 | xargs docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}')"
  docker run --rm --network "$net" -e MC_HOST_x="http://${MINIO_ROOT_USER}:${MINIO_ROOT_PASSWORD}@minio:9000" --entrypoint /bin/sh minio/mc:latest -c "$1"
}
APP_SERVICES="hrms-gateway hrms-identity hrms-workforce hrms-time hrms-payroll hrms-operations hrms-platform"
MIGRATORS="migrate-identity migrate-workforce migrate-time migrate-payroll migrate-operations"

echo "== reset-staging: database '$DB', bucket '$BUCKET' =="
echo "tenants to be removed:"
psql_q -c "SELECT '  ' || code || '  ' || legal_name || '  [' || status || ']' FROM companies ORDER BY created_at" 2>/dev/null || echo "  (schema not initialised)"
if [ "$DRY" -eq 1 ]; then
  echo "dry run: would stop services, drop schema public, re-run: $MIGRATORS, empty bucket '$BUCKET', flush Redis, start services."; exit 0
fi

echo "== stopping application services"
# shellcheck disable=SC2086
$DC stop $APP_SERVICES >/dev/null 2>&1 || true

echo "== dropping and recreating schema public"
psql_q -c "DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public AUTHORIZATION $OWNER; GRANT USAGE ON SCHEMA public TO hrms_app;" >/dev/null

echo "== re-running migrations"
for m in $MIGRATORS; do
  echo "  $m"
  $DC run --rm --no-deps "$m" >/dev/null
done

echo "== emptying MinIO bucket '$BUCKET' (all tenant prefixes)"
mc_run "mc mb --ignore-existing x/$BUCKET >/dev/null && mc rm --recursive --force x/$BUCKET >/dev/null 2>&1 || true"

echo "== flushing Redis (sessions, rate limits, reset codes)"
$DC exec -T redis redis-cli -a "${REDIS_PASSWORD:-}" --no-auth-warning FLUSHALL >/dev/null

echo "== starting services (identity bootstraps the platform admin)"
# shellcheck disable=SC2086
$DC up -d $APP_SERVICES >/dev/null

echo "== verifying"
for i in $(seq 1 60); do
  n="$(psql_q -c "SELECT count(*) FROM users WHERE role='PLATFORM_ADMIN'" 2>/dev/null || echo 0)"
  [ "$n" = "1" ] && break; sleep 2
done
users="$(psql_q -c "SELECT count(*) FROM users")"; companies="$(psql_q -c "SELECT count(*) FROM companies")"
objects="$(mc_run "mc ls --recursive x/$BUCKET | wc -l" | tr -d '[:space:]')"
echo "  platform admins: $n   total users: $users   companies: $companies   objects in bucket: $objects"
if [ "$n" = "1" ] && [ "$users" = "1" ] && [ "$companies" = "0" ] && [ "$objects" = "0" ]; then
  echo "reset complete: sign in as ${BOOTSTRAP_PLATFORM_ADMIN_EMAIL} (password change is forced on first login) and onboard the client company."
else
  echo "reset finished but verification failed (see counts above); check: $DC logs hrms-identity" >&2; exit 1
fi
