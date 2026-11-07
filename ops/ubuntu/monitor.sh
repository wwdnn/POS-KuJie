#!/bin/sh
# External liveness monitor: run every 5 minutes by systemd timer.
# Sends Telegram alert on state transitions only (no spam), never blocks POS.
set -u
BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
STATE_FILE="${STATE_FILE:-/var/lib/thekujie/monitor.state}"
TELEGRAM_BOT_URL="${TELEGRAM_BOT_URL:-}"
TELEGRAM_CHAT_ID="${TELEGRAM_CHAT_ID:-}"

CODE=$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$BASE_URL/readyz" || echo 000)
if [ "$CODE" = "200" ]; then NOW=up; else NOW=down; fi
PREV=unknown
[ -f "$STATE_FILE" ] && PREV=$(cat "$STATE_FILE")
echo "$NOW" >"$STATE_FILE"
[ "$NOW" = "$PREV" ] && exit 0

[ -z "$TELEGRAM_BOT_URL" ] || [ -z "$TELEGRAM_CHAT_ID" ] && exit 0
if [ "$NOW" = "down" ]; then TEXT="The Kujie GANGGUAN: /readyz HTTP $CODE"; else TEXT="The Kujie PULIH: /readyz 200"; fi
curl -s -o /dev/null --max-time 10 -X POST "$TELEGRAM_BOT_URL" \
  -H 'Content-Type: application/json' \
  -d "{\"chat_id\":\"$TELEGRAM_CHAT_ID\",\"text\":\"$TEXT\"}"
exit 0
