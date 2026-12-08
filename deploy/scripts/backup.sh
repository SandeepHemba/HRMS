#!/usr/bin/env bash
# Timestamped backup of PostgreSQL (custom compressed format) and the MinIO bucket, with retention pruning.
#   deploy/scripts/backup.sh            (run from anywhere; reads deploy/.env)
# Env: BACKUP_DIR (default /var/backups/hrms), BACKUP_RETENTION_DAYS (default 14), COMPOSE_FILES (default prod overlay if present)
# Schedule: 0 2 * * *  /opt/hrms/deploy/scripts/backup.sh >> /var/log/hrms-backup.log 2>&1
set -euo pipefail
export MSYS_NO_PATHCONV=1   # Git Bash on Windows must not rewrite container paths such as /bin/sh; no-op on Linux

DEPLOY_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DEPLOY_DIR"
# .env is KEY=VALUE (values may contain spaces), so read single keys instead of sourcing it.
envget() { local v="${!1:-}"; if [ -z "$v" ] && [ -f .env ]; then v="$(grep -E "^$1=" .env | tail -n1 | cut -d= -f2- | sed -e 's/^"//' -e 's/"$//')"; fi; printf '%s' "$v"; }
for k in SITE_DOMAIN BACKUP_DIR BACKUP_RETENTION_DAYS POSTGRES_DB POSTGRES_OWNER_USER MINIO_BUCKET MINIO_ROOT_USER MINIO_ROOT_PASSWORD; do export "$k=$(envget $k)"; done

BACKUP_DIR="${BACKUP_DIR:-/var/backups/hrms}"
RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-14}"
DB="${POSTGRES_DB:-hrms}"
OWNER="${POSTGRES_OWNER_USER:-hrms_owner}"
BUCKET="${MINIO_BUCKET:-hrms}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
if [ -z "${COMPOSE_FILES:-}" ]; then
  COMPOSE_FILES="-f docker-compose.yml"
  [ -f docker-compose.prod.yml ] && [ -n "$SITE_DOMAIN" ] && COMPOSE_FILES="$COMPOSE_FILES -f docker-compose.prod.yml"
fi
# shellcheck disable=SC2086
DC="docker compose $COMPOSE_FILES"

mkdir -p "$BACKUP_DIR/db" "$BACKUP_DIR/minio"
chmod 700 "$BACKUP_DIR"

echo "[$(date -u +%FT%TZ)] pg_dump -> db/hrms-$STAMP.dump"
TMP="$BACKUP_DIR/db/.hrms-$STAMP.dump.partial"
trap 'rm -f "$TMP"' ERR
$DC exec -T postgres pg_dump -U "$OWNER" -d "$DB" --format=custom --compress=9 > "$TMP"
[ -s "$TMP" ] || { echo "empty dump, aborting" >&2; rm -f "$TMP"; exit 1; }
mv "$TMP" "$BACKUP_DIR/db/hrms-$STAMP.dump"
( cd "$BACKUP_DIR/db" && sha256sum "hrms-$STAMP.dump" > "hrms-$STAMP.dump.sha256" )

echo "[$(date -u +%FT%TZ)] mirroring MinIO bucket '$BUCKET' -> minio/$BUCKET"
NET="$($DC ps -q minio | head -n1 | xargs docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}')"
docker run --rm --network "$NET" -v "$BACKUP_DIR/minio:/backup" \
  -e MC_HOST_src="http://${MINIO_ROOT_USER}:${MINIO_ROOT_PASSWORD}@minio:9000" \
  --entrypoint /bin/sh minio/mc:latest -c "mc mirror --overwrite --remove src/$BUCKET /backup/$BUCKET"

echo "[$(date -u +%FT%TZ)] pruning dumps older than ${RETENTION_DAYS}d"
find "$BACKUP_DIR/db" -type f \( -name 'hrms-*.dump' -o -name 'hrms-*.dump.sha256' \) -mtime +"$RETENTION_DAYS" -print -delete

echo "[$(date -u +%FT%TZ)] done: $BACKUP_DIR/db/hrms-$STAMP.dump ($(du -h "$BACKUP_DIR/db/hrms-$STAMP.dump" | cut -f1))"
