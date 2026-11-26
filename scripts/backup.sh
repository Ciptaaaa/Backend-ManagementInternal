#!/usr/bin/env bash
set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-./backups}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"
TIMESTAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="${BACKUP_DIR}/backup_${TIMESTAMP}.dump"

mkdir -p "${BACKUP_DIR}"

echo "[$(date -u +%FT%TZ)] Memulai pg_dump ke ${OUT_FILE}"
if ! pg_dump -Fc -f "${OUT_FILE}" "${DB_URL:-}"; then
  echo "[$(date -u +%FT%TZ)] ERROR: pg_dump gagal" >&2
  rm -f "${OUT_FILE}"
  exit 1
fi

find "${BACKUP_DIR}" -type f -name 'backup_*.dump' -mtime +"${RETENTION_DAYS}" -delete
echo "[$(date -u +%FT%TZ)] Backup selesai: ${OUT_FILE}"
