#!/usr/bin/env bash
# Siapkan database development dan test di PostgreSQL lokal yang sudah jalan.
#
# Sandi tidak pernah ditulis di berkas ini maupun di repo. Sekali jalan,
# kredensial dititipkan ke ~/.pgpass milik libpq, lalu semua perintah
# berikutnya (psql, server Go, go test) mengambilnya sendiri tanpa prompt.
#
# Pakai:
#   scripts/dev-db.sh setup     # sekali saja: bikin role + 2 database + ~/.pgpass
#   scripts/dev-db.sh check     # pastikan koneksi hidup
#   scripts/dev-db.sh url       # cetak DATABASE_URL untuk dev
#   scripts/dev-db.sh test-url  # cetak DATABASE_URL untuk go test
set -euo pipefail

BIN="${PGBIN:-/Library/PostgreSQL/16/bin}"
HOST="${PGHOST_DEV:-127.0.0.1}"
PORT="${PGPORT_DEV:-5432}"
SUPERUSER="${PGSUPERUSER:-postgres}"
ROLE=thekujie
DEV_DB=thekujie_dev
TEST_DB=thekujie_test

dev_url()  { printf 'postgresql://%s@%s:%s/%s?sslmode=disable\n' "$ROLE" "$HOST" "$PORT" "$DEV_DB"; }
test_url() { printf 'postgresql://%s@%s:%s/%s?sslmode=disable\n' "$ROLE" "$HOST" "$PORT" "$TEST_DB"; }

case "${1:-check}" in
setup)
  # Sandi role dibaca langsung dari terminal, tidak pernah lewat argumen
  # perintah: argumen terlihat di `ps` oleh proses lain di mesin ini.
  read -rsp "Sandi baru untuk role $ROLE: " PGAPPPASS; echo
  [ -n "$PGAPPPASS" ] || { echo "sandi kosong, batal" >&2; exit 1; }

  echo "Masuk sebagai $SUPERUSER (akan diminta sandi superuser)..."
  "$BIN/psql" -h "$HOST" -p "$PORT" -U "$SUPERUSER" -d postgres -v ON_ERROR_STOP=1 \
    -v role="$ROLE" -v pw="$PGAPPPASS" <<'SQL'
select format('create role %I login password %L', :'role', :'pw')
  where not exists (select 1 from pg_roles where rolname = :'role') \gexec
select format('alter role %I login password %L', :'role', :'pw') \gexec
select format('create database %I owner %I', 'thekujie_dev', :'role')
  where not exists (select 1 from pg_database where datname = 'thekujie_dev') \gexec
select format('create database %I owner %I', 'thekujie_test', :'role')
  where not exists (select 1 from pg_database where datname = 'thekujie_test') \gexec
SQL

  touch ~/.pgpass && chmod 600 ~/.pgpass
  # Baris lama untuk role ini dibuang dulu supaya ganti sandi tidak
  # meninggalkan entri basi yang dipakai libpq lebih dulu.
  grep -v ":${ROLE}:" ~/.pgpass > ~/.pgpass.tmp 2>/dev/null || true
  printf '%s:%s:*:%s:%s\n' "$HOST" "$PORT" "$ROLE" "$PGAPPPASS" >> ~/.pgpass.tmp
  mv ~/.pgpass.tmp ~/.pgpass && chmod 600 ~/.pgpass
  unset PGAPPPASS
  echo "selesai. ~/.pgpass diperbarui (chmod 600, di luar Git)."
  "$0" check
  ;;
check)
  echo -n "dev  : "; "$BIN/psql" "$(dev_url)"  -tAc "select current_user || '@' || current_database()"
  echo -n "test : "; "$BIN/psql" "$(test_url)" -tAc "select current_user || '@' || current_database()"
  ;;
url)      dev_url ;;
test-url) test_url ;;
*) echo "pakai: $0 {setup|check|url|test-url}" >&2; exit 2 ;;
esac
