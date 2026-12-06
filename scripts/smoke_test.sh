#!/usr/bin/env bash
set -euo pipefail

WORKER_URL="${1:-${WORKER_URL:-}}"
ACCESS_PASSWORD="${2:-${ACCESS_PASSWORD:-}}"

if [[ -z "$WORKER_URL" || -z "$ACCESS_PASSWORD" ]]; then
  echo "Usage: $0 <WORKER_URL> <ACCESS_PASSWORD>" >&2
  echo "   or: WORKER_URL=... ACCESS_PASSWORD=... $0" >&2
  exit 1
fi

WORKER_URL="${WORKER_URL%/}"

echo "==> 1/3 Checking unauthenticated GET ${WORKER_URL}/_control/health expects 401..."
UNAUTH_CODE="$(curl -sS -o /dev/null -w '%{http_code}' "${WORKER_URL}/_control/health")"
if [[ "$UNAUTH_CODE" != "401" ]]; then
  echo "FAIL: Expected HTTP 401, got ${UNAUTH_CODE}" >&2
  exit 1
fi
echo "PASS: Got HTTP 401"

echo "==> 2/3 Checking authenticated GET ${WORKER_URL}/_control/health expects 200..."
HEALTH_RESP="$(curl -sS -w '\n%{http_code}' -H "Authorization: Bearer ${ACCESS_PASSWORD}" "${WORKER_URL}/_control/health")"
HEALTH_CODE="$(printf '%s\n' "$HEALTH_RESP" | tail -n1)"
HEALTH_BODY="$(printf '%s\n' "$HEALTH_RESP" | sed '$d')"
if [[ "$HEALTH_CODE" != "200" ]]; then
  echo "FAIL: Expected HTTP 200, got ${HEALTH_CODE}: ${HEALTH_BODY}" >&2
  exit 1
fi
echo "PASS: Got HTTP 200 -> ${HEALTH_BODY}"

echo "==> 3/3 Checking authenticated POST ${WORKER_URL}/_control/sync expects 200..."
SYNC_RESP="$(curl -sS -w '\n%{http_code}' -X POST -H "Authorization: Bearer ${ACCESS_PASSWORD}" "${WORKER_URL}/_control/sync")"
SYNC_CODE="$(printf '%s\n' "$SYNC_RESP" | tail -n1)"
SYNC_BODY="$(printf '%s\n' "$SYNC_RESP" | sed '$d')"
if [[ "$SYNC_CODE" != "200" ]]; then
  echo "FAIL: Expected HTTP 200, got ${SYNC_CODE}: ${SYNC_BODY}" >&2
  exit 1
fi
echo "PASS: Got HTTP 200 -> ${SYNC_BODY}"

echo "All smoke tests passed!"
