#!/usr/bin/env bash
# Pull the latest code, optionally back up the database, rebuild and restart,
# then wait for readiness. Usage: scripts/update.sh [--skip-backup]
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

SKIP_BACKUP=0
if [ "${1:-}" = "--skip-backup" ]; then
  SKIP_BACKUP=1
elif [ -n "${1:-}" ]; then
  echo "usage: scripts/update.sh [--skip-backup]" >&2
  exit 2
fi

if [ -f "$ROOT/.env" ] && [ "$SKIP_BACKUP" -ne 1 ]; then
  echo "==> taking a safety backup before updating"
  "$ROOT/scripts/backup.sh"
fi

if [ -d "$ROOT/.git" ]; then
  echo "==> pulling latest code"
  git pull --ff-only
fi

echo "==> rebuilding and restarting"
docker compose up -d --build
# Recreate the edge proxy so bind-mounted nginx config changes and refreshed
# api/web container IPs are picked up after every update.
docker compose up -d --force-recreate --no-deps edge

EDGE_PORT="$(sed -n 's/^EDGE_HTTP_PORT=//p' "$ROOT/.env" | tr -d '\r' | tail -n 1)"
EDGE_PORT="${EDGE_PORT:-8080}"
echo "==> waiting for http://127.0.0.1:${EDGE_PORT}/readyz"
READY=0
for _ in $(seq 1 90); do
  if curl -fsS "http://127.0.0.1:${EDGE_PORT}/readyz" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 2
done
if [ "$READY" -ne 1 ]; then
  echo "error: API did not become ready after update; check: docker compose logs --tail=100 api" >&2
  exit 1
fi
echo "update complete"
