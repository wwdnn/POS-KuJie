#!/bin/sh
# Drill update + smoke-failure auto-rollback + manual rollback in a temp dir, no root, no systemd.
# Needs two release tarballs: test-install.sh a.tar.gz b.tar.gz (build with build-release.sh, VERSION=a / b).
# A fake API on :8080 reports build of the FIRST release only, so updating to the second must roll back.
set -eu
A="$1"; B="$2"; D=$(mktemp -d); trap 'kill $SRV 2>/dev/null || true; rm -rf "$D"' EXIT
export THEKUJIE_ROOT="$D/opt" UNITS_DIR="$D/units" CADDY_DIR="$D/nocaddy" SYSTEMCTL=true SMOKE_TRIES=2
mkdir -p "$THEKUJIE_ROOT/releases" "$UNITS_DIR"
# macOS mv has no -T: use GNU mv from coreutils when present.
mv -T a b 2>/dev/null || { command -v gmv >/dev/null && mkdir -p "$D/bin" && ln -s "$(command -v gmv)" "$D/bin/mv" && PATH="$D/bin:$PATH"; }
HERE=$(cd "$(dirname "$0")" && pwd)
VA=$(basename "$A" | sed 's/^thekujie-\(.*\)-linux-[a-z0-9]*\.tar\.gz$/\1/')
mkdir -p "$D/api"; printf '{"api":"v1","build":"%s"}' "$VA" >"$D/api/version"; : >"$D/api/readyz"
( cd "$D/api" && python3 -m http.server 8080 --bind 127.0.0.1 >/dev/null 2>&1 ) & SRV=$!
sleep 1
SKIP_SMOKE=1 sh "$HERE/install.sh" update "$A" >/dev/null
[ "$(basename "$(readlink "$THEKUJIE_ROOT/current")")" = "$VA" ] || { echo "FAIL first update"; exit 1; }
if sh "$HERE/install.sh" update "$B" >/dev/null 2>&1; then echo "FAIL: bad smoke accepted"; exit 1; fi
[ "$(basename "$(readlink "$THEKUJIE_ROOT/current")")" = "$VA" ] || { echo "FAIL: not rolled back"; exit 1; }
if sh "$HERE/install.sh" update "$A" >/dev/null 2>&1; then echo "FAIL: duplicate release accepted"; exit 1; fi
cp "$A" "$D/bad.tar.gz"; cp "$A.sha256" "$D/bad.tar.gz.sha256"; printf x >>"$D/bad.tar.gz"
if sh "$HERE/install.sh" update "$D/bad.tar.gz" >/dev/null 2>&1; then echo "FAIL: corrupt tarball accepted"; exit 1; fi
echo "ok install drill"
