#!/usr/bin/env bash
# E2E web+server tanpa HP. Server uji sendiri (port 18086) + DB thekujie_test + vite preview (15186).
# Tidak menyentuh dev 8081 / thekujie_dev. Hasil ukur ditulis ke $OUT (default ~/.hermes/cache/scratch/e2e1), bukan repo.
# Opsional RESTORE_DATABASE_URL=<DB kosong lain> untuk skenario backup-restore.
# Butuh: psql, go, node, htpasswd, playwright-core (PLAYWRIGHT_CORE) dan Chromium (CHROME); lihat README di e2e.mjs.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
OUT=${OUT:-$HOME/.hermes/cache/scratch/e2e1}; mkdir -p "$OUT"
export PLAYWRIGHT_CORE=${PLAYWRIGHT_CORE:-/Applications/ChatGPT.app/Contents/Resources/cua_node/lib/node_modules/playwright-core}
export CHROME=${CHROME:-$HOME/Library/Caches/ms-playwright/chromium-1194/chrome-mac/Chromium.app/Contents/MacOS/Chromium}
API_PORT=18086 WEB_PORT=15186 METRICS_PORT=19096
DB_URL=$("$ROOT/scripts/dev-db.sh" test-url)
case "$DB_URL" in */thekujie_test\?*) ;; *) echo "DB bukan thekujie_test: batal" >&2; exit 1;; esac
PIDS=()
cleanup() { [ -f "$OUT/server.pid" ] && PIDS+=("$(cat "$OUT/server.pid")"); for p in "${PIDS[@]:-}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT

(cd "$ROOT/apps/server" && go build -o "$OUT/server" ./cmd/server)
(cd "$ROOT/apps/web" && npx vite build >/dev/null)

# DB bersih: daftar tabel sama dengan truncateAll di httpapi/support_test.go.
psql "$DB_URL" -v ON_ERROR_STOP=1 -q <<'SQL'
truncate audit_log, outbox_jobs, change_log, processed_actions, print_attempts, print_jobs,
  cash_transfers, cash_counts, cash_ledger_entries, refund_disbursements, refund_items, refunds,
  work_dispatches, emergency_notes, order_corrections, fulfillment_records, work_requirements,
  payment_verifications, payments, order_item_options, order_items, orders, customer_sessions, cafe_tables,
  menu_option_group_links, menu_options, option_groups, menu_items, media_objects, work_groups, menu_categories,
  operational_sessions, cash_accounts, login_attempts, staff_sessions, staff_users restart identity cascade;
alter sequence order_code_sequence restart;
update publication_state set position=0;
SQL
# Server (migrasi jalan saat start), lalu akun staf lewat psql (hash bcrypt dari htpasswd).
HASH=$(htpasswd -bnBC 4 "" secret | tr -d ':\n')
export DATABASE_URL="$DB_URL" PORT=$API_PORT METRICS_PORT=$METRICS_PORT MEDIA_DIR="$OUT/media"
"$OUT/server" >"$OUT/server.log" 2>&1 & SERVER_PID=$!; PIDS+=($SERVER_PID)
# e2e.mjs mematikan lalu menyalakan lagi server uji ini (SERVER_PID, SERVER_BIN) untuk skenario restart.
rm -f "$OUT/server.pid"; export SERVER_PID SERVER_BIN="$OUT/server"
# Opsional: restore drill. RESTORE_DATABASE_URL = DB kosong terpisah (bukan dev/test); butuh pg_dump, age, rclone tidak perlu.
if [ -n "${RESTORE_DATABASE_URL:-}" ]; then
  (cd "$ROOT/apps/server" && go build -o "$OUT/ops" ./cmd/ops)
  PGOPTIONS='-c client_min_messages=warning' psql "$RESTORE_DATABASE_URL" -v ON_ERROR_STOP=1 -q -c 'drop schema public cascade; create schema public' >/dev/null
  export OPS_BIN="$OUT/ops" BACKUP_DIR="$OUT/backup"; rm -rf "$BACKUP_DIR"; mkdir -p "$BACKUP_DIR"
fi
for i in $(seq 40); do curl -sf "http://127.0.0.1:$API_PORT/healthz" >/dev/null && break; sleep 0.5; done
curl -sf "http://127.0.0.1:$API_PORT/healthz" >/dev/null || { echo "server tidak naik, lihat $OUT/server.log" >&2; exit 1; }
psql "$DB_URL" -v ON_ERROR_STOP=1 -q -c "insert into staff_users(id,username,name,role,password_hash,active) values ('admin','admin','Admin','admin','$HASH',true),('cashier','cashier','Kasir','cashier','$HASH',true)" -c "insert into cash_accounts(id,name,kind) values ('drawer','Laci','drawer'),('cafe','Kafe','cafe')"

cd "$ROOT/apps/web"
VITE_PROXY_TARGET="http://127.0.0.1:$API_PORT" npx vite preview --host 127.0.0.1 --port $WEB_PORT --strictPort >"$OUT/web.log" 2>&1 & PIDS+=($!)
for i in $(seq 40); do curl -sf "http://127.0.0.1:$WEB_PORT/" >/dev/null && break; sleep 0.5; done
API="http://127.0.0.1:$API_PORT" WEB="http://127.0.0.1:$WEB_PORT" OUT="$OUT" node e2e/e2e.mjs | tee "$OUT/e2e.out"
