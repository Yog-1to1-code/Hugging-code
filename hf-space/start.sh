#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORKSPACE_DIR="/tmp/workspace"
OPENCODE_HOST="127.0.0.1"
OPENCODE_PORT="4096"
SYNC_PID_FILE="/tmp/opencode_sync_loop.pid"

echo "[start] Configuring git..."
git config --global user.name "${GIT_USER_NAME:-OpenCode Cloud}"
git config --global user.email "${GIT_USER_EMAIL:-opencode@users.noreply.github.com}"

if [[ -n "${GITHUB_TOKEN:-}" ]]; then
  git config --global credential.helper '!f() { printf "username=x-access-token\npassword=%s\n" "$GITHUB_TOKEN"; }; f'
else
  echo "[start] GITHUB_TOKEN is unset; skipping git credential helper."
fi

mkdir -p "$WORKSPACE_DIR"

echo "[start] Restoring OpenCode state from Google Drive..."
"${SCRIPT_DIR}/sync_gdrive.sh" restore

if ! command -v opencode >/dev/null 2>&1; then
  echo "[start] Installing opencode-ai globally..."
  npm install -g opencode-ai
else
  echo "[start] opencode is already installed: $(command -v opencode)"
fi

# Start periodic 10-minute backup loop if not already running
if [[ ! -f "$SYNC_PID_FILE" ]] || ! kill -0 "$(cat "$SYNC_PID_FILE" 2>/dev/null)" 2>/dev/null; then
  (
    while true; do
      sleep 600
      "${SCRIPT_DIR}/sync_gdrive.sh" backup || echo "[start] Periodic backup failed." >&2
    done
  ) >/tmp/opencode_sync_loop.log 2>&1 &
  echo $! > "$SYNC_PID_FILE"
  echo "[start] Started periodic backup loop (PID $(cat "$SYNC_PID_FILE"))."
fi

# Start opencode web if not already listening
if ! curl -s -o /dev/null "http://${OPENCODE_HOST}:${OPENCODE_PORT}/" 2>/dev/null; then
  echo "[start] Starting opencode web on ${OPENCODE_HOST}:${OPENCODE_PORT}..."
  (
    cd "$WORKSPACE_DIR"
    nohup opencode web --port "$OPENCODE_PORT" --hostname "$OPENCODE_HOST" >/tmp/opencode.log 2>&1 &
  )
fi

echo "[start] Waiting for opencode web to become reachable..."
for _ in $(seq 1 60); do
  if curl -s -o /dev/null "http://${OPENCODE_HOST}:${OPENCODE_PORT}/" 2>/dev/null; then
    echo "[start] opencode web is reachable on ${OPENCODE_HOST}:${OPENCODE_PORT}."
    break
  fi
  sleep 1
done

if ! curl -s -o /dev/null "http://${OPENCODE_HOST}:${OPENCODE_PORT}/" 2>/dev/null; then
  echo "[start] Warning: opencode web did not become reachable within 60s." >&2
fi

if [[ "${1:-}" == "--setup-only" ]]; then
  exit 0
fi

echo "[start] Starting Uvicorn on 0.0.0.0:7860..."
exec uvicorn app:app --host 0.0.0.0 --port 7860 --app-dir "$SCRIPT_DIR"
