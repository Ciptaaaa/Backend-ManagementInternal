#!/usr/bin/env bash
set -euo pipefail

DUMP_FILE="${1:-}"
if [ -z "${DUMP_FILE}" ] || [ ! -f "${DUMP_FILE}" ]; then
  echo "Penggunaan: $0 <path-ke-file-dump>" >&2
  exit 1
fi

if [ -z "${DB_URL:-}" ]; then
  echo "ERROR: DB_URL wajib diset" >&2
  exit 1
fi

echo "Memulihkan ${DUMP_FILE} ke database target..."
pg_restore --clean --if-exists --no-owner -d "${DB_URL}" "${DUMP_FILE}"
echo "Restore selesai."
