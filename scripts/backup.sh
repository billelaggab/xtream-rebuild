#!/usr/bin/env bash
# Backup the xtream-rebuild database (and .env) into backups/<UTC timestamp>/.
#
# Usage:
#   scripts/backup.sh [--keep-days N] [--dir DIR]
#
# Environment:
#   BACKUP_DIR              default: <repo>/backups
#   BACKUP_RETENTION_DAYS   default: 14
#
# Cron example (daily 03:30):
#   30 3 * * * cd /opt/xtream-rebuild && scripts/backup.sh >> backups/backup.log 2>&1
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

KEEP_DAYS="${BACKUP_RETENTION_DAYS:-14}"
BACKUP_ROOT="${BACKUP_DIR:-$ROOT/backups}"

while [ $# -gt 0 ]; do
  case "$1" in
    --keep-days)
      KEEP_DAYS="${2:?--keep-days requires a number}"
      shift 2
      ;;
    --dir)
      BACKUP_ROOT="${2:?--dir requires a path}"
      shift 2
      ;;
    -h|--help)
      sed -n '2,14p' "$0"
      exit 0
      ;;
    *)
      echo "unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

if [ ! -f "$ROOT/.env" ]; then
  echo "error: $ROOT/.env not found (run scripts/install.sh or copy .env.example)" >&2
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

umask 077
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT="$BACKUP_ROOT/$STAMP"
mkdir -p "$OUT"

echo "==> dumping database to $OUT/db.sql.gz"
docker compose exec -T db sh -c \
  'MYSQL_PWD="$MARIADB_ROOT_PASSWORD" exec mariadb-dump -uroot --single-transaction --quick --routines --triggers --events --default-character-set=utf8mb4 "$MARIADB_DATABASE"' \
  | gzip -9 > "$OUT/db.sql.gz"

if [ ! -s "$OUT/db.sql.gz" ]; then
  echo "error: database dump is empty" >&2
  rm -rf "$OUT"
  exit 1
fi

# Quick sanity check that the dump actually contains SQL.
if ! gzip -dc "$OUT/db.sql.gz" | head -n 20 | grep -q 'MariaDB dump\|MySQL dump\|CREATE TABLE'; then
  echo "error: dump does not look like a SQL dump" >&2
  rm -rf "$OUT"
  exit 1
fi

echo "==> copying configuration"
cp "$ROOT/.env" "$OUT/env.backup"
chmod 600 "$OUT/env.backup"

{
  echo "created_at=$STAMP"
  echo "git_commit=$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)"
  echo "db_dump=db.sql.gz"
} > "$OUT/MANIFEST"

( cd "$OUT" && sha256sum db.sql.gz env.backup > SHA256SUMS )
chmod 600 "$OUT/db.sql.gz" "$OUT/SHA256SUMS" "$OUT/MANIFEST"

if [ "$KEEP_DAYS" -gt 0 ] 2>/dev/null; then
  echo "==> pruning backups older than $KEEP_DAYS day(s)"
  find "$BACKUP_ROOT" -mindepth 1 -maxdepth 1 -type d -mtime +"$((KEEP_DAYS - 1))" -print -exec rm -rf {} + 2>/dev/null || true
fi

SIZE="$(du -h "$OUT/db.sql.gz" | cut -f1)"
echo "backup complete: $OUT (db.sql.gz ${SIZE})"
