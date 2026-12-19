#!/usr/bin/env bash
# Restore a dump into the production database. DESTRUCTIVE: existing data is replaced.
# Usage: tools/backup/restore.sh backups/esim-YYYYmmddTHHMMSSZ.dump
set -euo pipefail
cd "$(dirname "$0")/../.."
[ $# -eq 1 ] && [ -f "$1" ] || { echo "usage: $0 <dump file>" >&2; exit 2; }
COMPOSE="docker compose --env-file .env.prod -f docker-compose.prod.yml"
read -r -p "This REPLACES the current database with $1. Type 'restore' to continue: " a
[ "$a" = restore ] || { echo aborted; exit 1; }
$COMPOSE stop api
$COMPOSE exec -T postgres sh -c 'pg_restore --clean --if-exists --no-owner -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < "$1"
$COMPOSE start api
echo "restored from $1"
