#!/usr/bin/env bash
# Daily PostgreSQL backup for the production stack. Keeps the newest $KEEP dumps (default 14).
# Usage (from the repo root, e.g. from cron):  tools/backup/backup.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
COMPOSE="docker compose --env-file .env.prod -f docker-compose.prod.yml"
KEEP=${KEEP:-14}
mkdir -p backups
f="backups/esim-$(date -u +%Y%m%dT%H%M%SZ).dump"
$COMPOSE exec -T postgres sh -c 'pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"' > "$f.tmp"
[ -s "$f.tmp" ] && mv "$f.tmp" "$f" || { rm -f "$f.tmp"; echo "backup failed" >&2; exit 1; }
chmod 600 "$f"
ls -1t backups/esim-*.dump | tail -n +$((KEEP + 1)) | xargs -r rm -f
echo "backup written: $f"
