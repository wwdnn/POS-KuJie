#!/bin/sh
# Install, update or roll back on the Ubuntu host. Run as root.
#   install.sh install  <release.tar.gz>   first time: user, dirs, units, Caddyfile, release
#   install.sh update   <release.tar.gz>   unpack, verify, swap `current`, restart, smoke, auto-rollback
#   install.sh rollback                    point `current` at the previous release
# Layout: /opt/thekujie/releases/<version>, /opt/thekujie/current -> release, data in /var/lib/thekujie.
# Secrets live only in /etc/thekujie/thekujie.env, which this script never overwrites.
set -eu
BASE="${THEKUJIE_ROOT:-/opt/thekujie}"
cmd="${1:-}"; tarball="${2:-}"
log() { echo "install: $*"; }
die() { echo "install: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || [ -n "${THEKUJIE_ROOT:-}" ] || die "run as root"
SYSTEMCTL="${SYSTEMCTL:-systemctl}"
UNITS="${UNITS_DIR:-/etc/systemd/system}"
CADDY="${CADDY_DIR:-/etc/caddy}"

unpack() {
  [ -f "$tarball" ] || die "release tarball required"
  if [ -f "$tarball.sha256" ]; then ( cd "$(dirname "$tarball")" && sha256sum -c "$(basename "$tarball").sha256" >/dev/null ) || die "tarball checksum mismatch"; else die "missing $tarball.sha256"; fi
  tmp=$(mktemp -d "$BASE/.unpack.XXXXXX"); tar -C "$tmp" --no-same-owner -xzf "$tarball"
  rel=$(ls "$tmp"); ver=$(cat "$tmp/$rel/VERSION")
  ( cd "$tmp/$rel" && sha256sum -c SHA256SUMS >/dev/null ) || { rm -rf "$tmp"; die "release content checksum mismatch"; }
  [ -d "$BASE/releases/$ver" ] && { rm -rf "$tmp"; die "release $ver already installed"; }
  mv "$tmp/$rel" "$BASE/releases/$ver"; rm -rf "$tmp"   # rm -rf: a macOS-built tarball may leave ._ files behind
  VERSION_NEW="$ver"
}

swap() { # atomic: new symlink then rename over current; the old target stays as `previous`
  old=$(readlink "$BASE/current" 2>/dev/null || true)
  [ -z "$old" ] || ln -sfn "$old" "$BASE/previous"
  ln -sfn "$BASE/releases/$1" "$BASE/current.new" && mv -T "$BASE/current.new" "$BASE/current"
}

restart_all() { $SYSTEMCTL restart thekujie-api.service thekujie-worker.service; }

smoke() { # readyz 200 and /version reports the expected build
  [ -n "${SKIP_SMOKE:-}" ] && return 0
  i=0; while [ $i -lt "${SMOKE_TRIES:-30}" ]; do
    if curl -fsS --max-time 3 http://127.0.0.1:8080/readyz >/dev/null 2>&1 &&
       curl -fsS --max-time 3 http://127.0.0.1:8080/version | grep -q "\"build\":\"$1\""; then return 0; fi
    i=$((i+1)); sleep 1
  done; return 1
}

case "$cmd" in
install)
  id thekujie >/dev/null 2>&1 || useradd --system --home /var/lib/thekujie --shell /usr/sbin/nologin thekujie
  mkdir -p "$BASE/releases" /var/lib/thekujie/media /var/lib/thekujie/backups /etc/thekujie
  chown -R thekujie:thekujie /var/lib/thekujie; chmod 0700 /var/lib/thekujie
  chown root:thekujie /etc/thekujie; chmod 0750 /etc/thekujie
  unpack
  cp "$BASE/releases/$VERSION_NEW"/systemd/*.service "$BASE/releases/$VERSION_NEW"/systemd/*.timer $UNITS/
  if [ -d $CADDY ]; then
    cp "$BASE/releases/$VERSION_NEW/caddy/Caddyfile" $CADDY/Caddyfile.new
    caddy validate --config $CADDY/Caddyfile.new >/dev/null || die "Caddyfile invalid"
    mv $CADDY/Caddyfile.new $CADDY/Caddyfile
  fi
  swap "$VERSION_NEW"
  $SYSTEMCTL daemon-reload
  [ -f /etc/thekujie/thekujie.env ] || die "installed; now create /etc/thekujie/thekujie.env (see ops/ubuntu/thekujie.env.example) and start the units"
  $SYSTEMCTL enable --now thekujie-api.service thekujie-worker.service thekujie-backup.timer thekujie-monitor.timer
  [ -d $CADDY ] && $SYSTEMCTL reload caddy
  smoke "$VERSION_NEW" || die "smoke failed; run: install.sh rollback"
  log "installed $VERSION_NEW" ;;
update)
  prev=$(readlink "$BASE/current" || true)
  unpack
  if [ -d $CADDY ]; then
    cp "$BASE/releases/$VERSION_NEW/caddy/Caddyfile" $CADDY/Caddyfile.new
    caddy validate --config $CADDY/Caddyfile.new >/dev/null || die "Caddyfile invalid, nothing changed"
    mv $CADDY/Caddyfile.new $CADDY/Caddyfile; $SYSTEMCTL reload caddy
  fi
  cp "$BASE/releases/$VERSION_NEW"/systemd/*.service "$BASE/releases/$VERSION_NEW"/systemd/*.timer $UNITS/
  $SYSTEMCTL daemon-reload
  swap "$VERSION_NEW"; restart_all
  if smoke "$VERSION_NEW"; then log "updated to $VERSION_NEW"; exit 0; fi
  # Forward-only schema: migrations are additive, so the previous binary still runs. If a
  # migration was not backward compatible, fix forward instead of rolling back.
  log "smoke failed, rolling back to $prev"
  [ -n "$prev" ] || die "no previous release"
  swap "$(basename "$prev")"; restart_all
  die "rolled back to $(basename "$prev")" ;;
rollback)
  cur=$(basename "$(readlink "$BASE/current")")
  prev=$(basename "$(readlink "$BASE/previous" 2>/dev/null || true)")
  [ -d "$BASE/releases/$prev" ] || die "no previous release"
  swap "$prev"; restart_all; smoke "$prev" || die "rollback target $prev failed smoke"
  log "rolled back $cur -> $prev" ;;
*) die "usage: install.sh install|update <release.tar.gz> | rollback" ;;
esac
