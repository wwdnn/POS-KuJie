#!/bin/sh
# Create the first admin on this host. Password is typed here, never passed as a flag.
# Usage on the server: sudo sh /opt/thekujie/current/bin/create-admin.sh <username> ["Nama"]
set -eu
[ "$(id -u)" = 0 ] || { echo "jalankan dengan sudo" >&2; exit 1; }
[ $# -ge 1 ] || { echo "pakai: create-admin.sh <username> [nama]" >&2; exit 2; }
printf "Password (8+ karakter, tidak tampil): " >&2
stty -echo; read -r pw; stty echo; echo >&2
set -a; . /etc/thekujie/thekujie.env; set +a
ADMIN_USERNAME="$1" ADMIN_NAME="${2:-Admin}" ADMIN_PASSWORD="$pw" /opt/thekujie/current/bin/ops create-admin
