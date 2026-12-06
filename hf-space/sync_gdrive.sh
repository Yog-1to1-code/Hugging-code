#!/usr/bin/env bash
set -euo pipefail

MODE="${1:-}"
if [[ "$MODE" != "restore" && "$MODE" != "backup" ]]; then
  echo "Usage: $0 {restore|backup}" >&2
  exit 1
fi

if [[ -z "${RCLONE_CONFIG_GDRIVE_TOKEN:-}" ]]; then
  echo "[sync_gdrive] RCLONE_CONFIG_GDRIVE_TOKEN is unset; skipping $MODE."
  exit 0
fi

SHARE_DIR="${HOME}/.local/share/opencode"
CONFIG_DIR="${HOME}/.config/opencode"
RCLONE_CONF_DIR="${HOME}/.config/rclone"
RCLONE_CONF_FILE="${RCLONE_CONF_DIR}/rclone.conf"
BACKUP_DIR="/tmp/opencode_backup"
REMOTE_ROOT="gdrive:opencode-cloud-state"
LOCK_DIR="/tmp/opencode_sync.lock"

cleanup() {
  rmdir "$LOCK_DIR" 2>/dev/null || true
}

if ! mkdir "$LOCK_DIR" 2>/dev/null; then
  echo "[sync_gdrive] Another sync is already in progress; skipping $MODE."
  exit 0
fi
trap cleanup EXIT

mkdir -p "$RCLONE_CONF_DIR"
umask 077
{
  echo "[gdrive]"
  echo "type = drive"
  echo "scope = drive"
  if [[ -n "${RCLONE_CONFIG_GDRIVE_CLIENT_ID:-}" ]]; then
    echo "client_id = ${RCLONE_CONFIG_GDRIVE_CLIENT_ID}"
  fi
  if [[ -n "${RCLONE_CONFIG_GDRIVE_CLIENT_SECRET:-}" ]]; then
    echo "client_secret = ${RCLONE_CONFIG_GDRIVE_CLIENT_SECRET}"
  fi
  echo "token = ${RCLONE_CONFIG_GDRIVE_TOKEN}"
} > "$RCLONE_CONF_FILE"
chmod 600 "$RCLONE_CONF_FILE"

if [[ "$MODE" == "restore" ]]; then
  echo "[sync_gdrive] Restoring OpenCode state from ${REMOTE_ROOT}..."
  mkdir -p "$SHARE_DIR" "$CONFIG_DIR"

  if rclone lsf "${REMOTE_ROOT}/share" >/dev/null 2>&1; then
    rclone copy "${REMOTE_ROOT}/share" "$SHARE_DIR"
  else
    echo "[sync_gdrive] No remote share directory found; starting fresh."
  fi

  if rclone lsf "${REMOTE_ROOT}/config" >/dev/null 2>&1; then
    rclone copy "${REMOTE_ROOT}/config" "$CONFIG_DIR"
  else
    echo "[sync_gdrive] No remote config directory found; starting fresh."
  fi

  echo "[sync_gdrive] Restore complete."
  exit 0
fi

# Backup mode
echo "[sync_gdrive] Starting backup to ${REMOTE_ROOT}..."
rm -rf "$BACKUP_DIR"
mkdir -p "${BACKUP_DIR}/share" "${BACKUP_DIR}/config"

if [[ -d "$SHARE_DIR" ]]; then
  # Copy non-SQLite files while preserving directory structure
  while IFS= read -r -d '' file; do
    rel="${file#"${SHARE_DIR}/"}"
    dest="${BACKUP_DIR}/share/${rel}"
    mkdir -p "$(dirname "$dest")"
    cp -p "$file" "$dest"
  done < <(find "$SHARE_DIR" -type f ! -name '*.db' ! -name '*.db-wal' ! -name '*.db-shm' ! -name '*.db-journal' -print0)

  # Create atomic SQLite snapshots for any .db files
  while IFS= read -r -d '' db_file; do
    rel="${db_file#"${SHARE_DIR}/"}"
    dest_db="${BACKUP_DIR}/share/${rel}"
    mkdir -p "$(dirname "$dest_db")"
    sqlite3 "$db_file" ".backup '${dest_db}'"
  done < <(find "$SHARE_DIR" -type f -name '*.db' -print0)

  rclone copy "${BACKUP_DIR}/share" "${REMOTE_ROOT}/share"
fi

if [[ -d "$CONFIG_DIR" ]]; then
  rclone copy "$CONFIG_DIR" "${REMOTE_ROOT}/config"
fi

rm -rf "$BACKUP_DIR"
echo "[sync_gdrive] Backup complete."
