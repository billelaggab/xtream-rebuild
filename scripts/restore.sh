#!/usr/bin/env bash
# Restore a database backup created by scripts/backup.sh.
#
# Usage:
#   scripts/restore.sh <backup-dir|db.sql.gz> [--yes]
#
# The current .env is used to reach the database. A copy of the .env that was
# active at backup time is stored in the backup directory (env.backup); compare
# it with the current .env before restoring across hosts.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

ASSUME_YES=0
TARGET=""
while [ $# -gt 0 ]; do
  case "$1" in
    --yes|-y)
      ASSUME_YES=1
      shift
      ;;
    -h|--help)
      sed -n '2,10p' "$0"
      exit 0
      ;;
    -*)
      echo "unknown option: $1" >&2
      exit 2
      ;;
    *)
      if [ -n "$TARGET" ]; then
        echo "error: only one backup path is allowed" >&2
        exit 2
      fi
      TARGET="$1"
      shift
      ;;
  esac
done

if [ -z "$TARGET" ]; then
  echo "usage: scripts/restore.sh <backup-dir|db.sql.gz> [--yes]" >&2
  exit 2
fi

if [ -d "$TARGET" ]; then
  DUMP="$TARGET/db.sql.gz"
  SUMS="$TARGET/SHA256SUMS"
else
  DUMP="$TARGET"
  SUMS="$(dirname "$TARGET")/SHA256SUMS"
fi
if [ ! -f "$DUMP" ]; then
  echo "error: dump not found: $DUMP" >&2
  exit 1
fi
if [ ! -f "$ROOT/.env" ]; then
  echo "error: $ROOT/.env not found" >&2
  exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
  echo "error: docker compose is not available" >&2
  exit 1
fi
if ! docker compose ps --status running --services 2>/dev/null | grep -qx 'db'; then
  echo "error: the 'db' service is not running" >&2
  exit 1
fi

if [ -f "$SUMS" ] && command -v sha256sum >/dev/null 2>&1; then
  echo "==> verifying checksums"
  ( cd "$(dirname "$DUMP")" && sha256sum --ignore-missing -c "$(basename "$SUMS")" )
fi

if [ "$ASSUME_YES" -ne 1 ]; then
  echo "WARNING: this will REPLACE the database in the running 'db' container with:"
  echo "  $DUMP"
  printf "Type 'restore' to continue: "
  read -r answer
  if [ "$answer" != "restore" ]; then
    echo "aborted"
    exit 1
  fi
fi

echo "==> stopping application services"
docker compose stop api streamd >/dev/null

echo "==> recreating database and importing dump"
docker compose exec -T db sh -c '
  set -e
  MYSQL_PWD="$MARIADB_ROOT_PASSWORD" mariadb -uroot -e \
    "DROP DATABASE IF EXISTS \`$MARIADB_DATABASE\`; CREATE DATABASE \`$MARIADB_DATABASE\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;"
'
gzip -dc "$DUMP" | docker compose exec -T db sh -c \
  'MYSQL_PWD="$MARIADB_ROOT_PASSWORD" exec mariadb -uroot --default-character-set=utf8mb4 "$MARIADB_DATABASE"'

echo "==> starting application services"
docker compose up -d api streamd >/dev/null

EDGE_PORT="$(sed -n 's/^EDGE_HTTP_PORT=//p' "$ROOT/.env" | tr -d '\r' | tail -n 1)"
EDGE_PORT="${EDGE_PORT:-8080}"
echo "==> waiting for http://127.0.0.1:${EDGE_PORT}/readyz"
READY=0
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${EDGE_PORT}/readyz" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 2
done
if [ "$READY" -ne 1 ]; then
  echo "error: API did not become ready; check: docker compose logs --tail=100 api" >&2
  exit 1
fi

echo "restore complete: database restored from $DUMP"
echo "note: pending migrations are applied automatically when the api starts."
