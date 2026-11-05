#!/bin/sh
# Daily backup: call the admin backup API, then copy to Drive if rclone is set.
# Run by launchd at 00:00 WIB (com.thekujie.backup.plist).
set -u
BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
ADMIN_USER="${ADMIN_USER:?set ADMIN_USER}"
ADMIN_PASS="${ADMIN_PASS:?set ADMIN_PASS}"
BACKUP_DIR="${BACKUP_DIR:-/var/lib/thekujie/backups}"
RCLONE_REMOTE="${RCLONE_REMOTE:-}"   # e.g. gdrive:thekujie-backups
LOG="${LOG:-/var/log/thekujie-backup.log}"

log() { echo "$(date -u +%FT%TZ) $*" >>"$LOG"; }

TOKEN=$(curl -fsS -X POST "$BASE_URL/api/v1/staff/auth/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}" \
  | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then log "FAIL login"; exit 1; fi

CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$BASE_URL/api/v1/admin/backups" \
  -H "Authorization: Bearer $TOKEN")
if [ "$CODE" != "201" ]; then log "FAIL backup api http=$CODE"; exit 1; fi
log "OK backup api"

if [ -n "$RCLONE_REMOTE" ]; then
  if rclone copy "$BACKUP_DIR" "$RCLONE_REMOTE" --max-age 48h >>"$LOG" 2>&1; then
    log "OK rclone"
  else
    log "FAIL rclone (local backup tetap aman)"
    exit 2
  fi
fi
