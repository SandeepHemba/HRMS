#!/usr/bin/env bash
# Restore PostgreSQL from a backup.sh dump and (optionally) the MinIO mirror.
#   deploy/scripts/restore.sh <dump-file> [--with-files] [--yes]
# Steps performed: verify checksum -> stop app services -> pg_restore --clean -> (mirror files back) -> start services.
# Restore the matching MinIO mirror from the same day; object keys referenced by the DB must exist.
set -euo pipefail
export MSYS_NO_PATHCONV=1   # Git Bash on Windows must not rewrite container paths such as /bin/sh; no-op on Linux

DUMP="${1:-}"; shift || true
WITH_FILES=0; YES=0
for a in "$@"; do case "$a" in --with-files) WITH_FILES=1;; --yes) YES=1;; *) echo "unknown option $a" >&2; exit 2;; esac; done
[ -n "$DUMP" ] && [ -f "$DUMP" ] || { echo "usage: $0 <dump-file> [--with-files] [--yes]" >&2; exit 2; }

DEPLOY_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DEPLOY_DIR"
# .env is KEY=VALUE (values may contain spaces), so read single keys instead of sourcing it.
envget() { local v="${!1:-}"; if [ -z "$v" ] && [ -f .env ]; then v="$(grep -E "^$1=" .env | tail -n1 | cut -d= -f2- | sed -e 's/^"//' -e 's/"$//')"; fi; printf '%s' "$v"; }
for k in SITE_DOMAIN BACKUP_DIR BACKUP_RETENTION_DAYS POSTGRES_DB POSTGRES_OWNER_USER MINIO_BUCKET MINIO_ROOT_USER MINIO_ROOT_PASSWORD; do export "$k=$(envget $k)"; done
BACKUP_DIR="${BACKUP_DIR:-/var/backups/hrms}"
DB="${POSTGRES_DB:-hrms}"; OWNER="${POSTGRES_OWNER_USER:-hrms_owner}"; BUCKET="${MINIO_BUCKET:-hrms}"
if [ -z "${COMPOSE_FILES:-}" ]; then
  COMPOSE_FILES="-f docker-compose.yml"
  [ -f docker-compose.prod.yml ] && [ -n "$SITE_DOMAIN" ] && COMPOSE_FILES="$COMPOSE_FILES -f docker-compose.prod.yml"
fi
# shellcheck disable=SC2086
DC="docker compose $COMPOSE_FILES"
APP_SERVICES=""
# only services defined in the active compose files (the "web" container exists in the prod overlay only)
DEFINED="$($DC config --services)"
for svc in web hrms-gateway hrms-identity hrms-workforce hrms-time hrms-payroll hrms-operations hrms-platform; do
  if printf '%s
' "$DEFINED" | grep -qx "$svc"; then APP_SERVICES="$APP_SERVICES $svc"; fi
done

if [ -f "$DUMP.sha256" ]; then ( cd "$(dirname "$DUMP")" && sha256sum -c "$(basename "$DUMP").sha256" ); else echo "warning: no checksum file next to the dump" >&2; fi

if [ "$YES" -ne 1 ]; then
  echo "This REPLACES database '$DB' with $DUMP. Current data will be lost."
  read -r -p "Type the database name to continue: " ans; [ "$ans" = "$DB" ] || { echo aborted; exit 1; }
fi

echo "stopping application services"
# shellcheck disable=SC2086
$DC stop $APP_SERVICES 2>/dev/null || true

echo "restoring database"
$DC exec -T postgres pg_restore -U "$OWNER" -d "$DB" --clean --if-exists --exit-on-error < "$DUMP"

if [ "$WITH_FILES" -eq 1 ]; then
  echo "restoring MinIO bucket '$BUCKET'"
  NET="$($DC ps -q minio | head -n1 | xargs docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}')"
  docker run --rm --network "$NET" -v "$BACKUP_DIR/minio:/backup:ro" \
    -e MC_HOST_dst="http://${MINIO_ROOT_USER}:${MINIO_ROOT_PASSWORD}@minio:9000" \
    --entrypoint /bin/sh minio/mc:latest -c "mc mb --ignore-existing dst/$BUCKET && mc mirror --overwrite /backup/$BUCKET dst/$BUCKET"
fi

echo "starting application services"
# shellcheck disable=SC2086
$DC up -d $APP_SERVICES
echo "restore complete; verify: curl -fsS https://\${SITE_DOMAIN:-localhost}/healthz and log in as a company admin"
