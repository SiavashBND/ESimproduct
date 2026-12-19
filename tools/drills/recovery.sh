#!/usr/bin/env bash
# Failure / recovery drill against a real API binary and a local PostgreSQL (needs pg_ctlcluster, psql, pg_dump).
# Usage: tools/drills/recovery.sh   (run from the repo root; exits non-zero on the first failed check)
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
WORK=$(mktemp -d)
PGURL=${PGURL:-postgres://postgres:postgres@localhost:5432}
PORT=18080
ok()   { echo "ok:   $*"; }
fail() { echo "FAIL: $*"; exit 1; }
cleanup() { [ -n "${API_PID:-}" ] && kill "$API_PID" 2>/dev/null || true; pg_ctlcluster 16 main start 2>/dev/null || true; psql "$PGURL/postgres" -qc "drop database if exists drill" -c "drop database if exists drill_restored" >/dev/null 2>&1 || true; rm -rf "$WORK"; }
trap cleanup EXIT

(cd "$ROOT/backend" && go build -o "$WORK/api" ./cmd/api)
psql "$PGURL/postgres" -qc "drop database if exists drill" -c "create database drill" >/dev/null

start_api() { # $1 = database name
  APP_ENV=development ENABLE_MOCK_ADAPTER=true DATABASE_URL="$PGURL/$1?sslmode=disable" HTTP_ADDR=":$PORT" \
  MASTER_KEY=$(printf 'k%.0s' {1..32} | base64 -w0) JWT_SECRET=$(printf 'j%.0s' {1..40}) \
  ADMIN_EMAIL=admin@example.com ADMIN_PASSWORD=drill-pass-12345 DEVICE_POLL_INTERVAL=0 ESIM_SYNC_INTERVAL=0 EMAIL_SYNC_INTERVAL=0 \
  "$WORK/api" >"$WORK/api.log" 2>&1 &
  API_PID=$!
  for _ in $(seq 40); do curl -sf "localhost:$PORT/health" >/dev/null && return 0; sleep 0.25; done
  fail "API did not start"; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 8 "$@" || true; }
login() { curl -s --max-time 8 -X POST "localhost:$PORT/api/v1/auth/login" -H 'Content-Type: application/json' -d '{"email":"admin@example.com","password":"drill-pass-12345"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["access_token"])'; }

start_api drill
[ "$(code localhost:$PORT/ready)" = 200 ] && ok "ready with database up" || fail "ready"
TOKEN=$(login)
curl -s -X POST "localhost:$PORT/api/v1/operators" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{"name":"Drill operator","country":"IR"}' >/dev/null
ok "data written (operator)"

# ---- 1. database outage ----
pg_ctlcluster 16 main stop -m fast
sleep 1
[ "$(code localhost:$PORT/health)" = 200 ] && ok "liveness stays 200 while the database is down" || fail "health during outage"
[ "$(code localhost:$PORT/ready)" = 503 ] && ok "readiness reports 503 during the outage" || fail "ready during outage"
RES=$(curl -s --max-time 10 -w ' %{http_code}' "localhost:$PORT/api/v1/operators" -H "Authorization: Bearer $TOKEN")
echo "$RES" | grep -q '"error"' && echo "$RES" | grep -Eq ' 503$' && ok "API answers with the JSON error envelope (${RES##* }) instead of hanging or crashing" || fail "outage response: $RES"
kill -0 "$API_PID" && ok "API process survived the outage" || fail "API died"
pg_ctlcluster 16 main start
for _ in $(seq 60); do [ "$(code localhost:$PORT/ready)" = 200 ] && break; sleep 0.5; done
[ "$(code localhost:$PORT/ready)" = 200 ] && ok "readiness recovers automatically (no restart)" || fail "no recovery"
[ "$(code "localhost:$PORT/api/v1/operators" -H "Authorization: Bearer $TOKEN")" = 200 ] && ok "authenticated requests work again" || fail "post-recovery request"
grep -q 'drill-pass-12345\|jjjjjjjj' "$WORK/api.log" && fail "secret found in logs" || ok "no secret in the API log"

# ---- 2. backup & restore ----
pg_dump -Fc "$PGURL/drill" -f "$WORK/backup.dump"
ok "pg_dump custom-format backup ($(du -h "$WORK/backup.dump" | cut -f1))"
psql "$PGURL/postgres" -qc "create database drill_restored" >/dev/null
pg_restore --no-owner -d "$PGURL/drill_restored" "$WORK/backup.dump"
for t in users roles permissions operators audit_logs; do
  a=$(psql -Atc "select count(*) from $t" "$PGURL/drill"); b=$(psql -Atc "select count(*) from $t" "$PGURL/drill_restored")
  [ "$a" = "$b" ] && ok "restored table $t has the same row count ($b)" || fail "row count differs for $t: $a vs $b"
done
kill "$API_PID"; wait "$API_PID" 2>/dev/null || true
start_api drill_restored
TOKEN=$(login) && [ -n "$TOKEN" ] && ok "API runs on the restored database and the admin can log in"
curl -s "localhost:$PORT/api/v1/operators" -H "Authorization: Bearer $TOKEN" | grep -q "Drill operator" && ok "restored data is served by the API" || fail "restored data missing"
echo "ALL DRILLS PASSED"
