#!/bin/sh
# Build one immutable release tarball on a dev/CI machine, never on the host.
# Output: dist/thekujie-<version>-linux-<arch>.tar.gz + .sha256, bin/sbom.json inside.
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
ARCH="${GOARCH:-amd64}"
VERSION="${VERSION:-$(git -C "$ROOT" describe --tags --always --dirty)}"
case "$VERSION" in *[!A-Za-z0-9._-]*|"") echo "bad VERSION: $VERSION" >&2; exit 1 ;; esac
OUT="$ROOT/dist"; STAGE="$OUT/stage/thekujie-$VERSION"
rm -rf "$OUT/stage"; mkdir -p "$STAGE/bin" "$STAGE/web" "$STAGE/caddy" "$STAGE/systemd"

cd "$ROOT/apps/server"
for cmd in server worker ops; do
  src=$cmd; [ "$cmd" = server ] && src=web
  LDFLAGS="-s -w"; [ "$cmd" = server ] && LDFLAGS="$LDFLAGS -X github.com/thekujie/server/internal/config.Build=$VERSION"
  CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/bin/$cmd" "./cmd/$src"
done
# SBOM: module list of the exact build, no extra tool.
{ printf '{"version":"%s","go":"%s","modules":[' "$VERSION" "$(go env GOVERSION)"
  go list -m -json all | sed 's/^}$/},/' | sed '$ s/},$/}/'
  printf ']}\n'; } >"$STAGE/bin/sbom.json"
cp "$ROOT/apps/server/config.json" "$STAGE/config.json"
cp "$ROOT/ops/ubuntu/monitor.sh" "$STAGE/bin/monitor.sh"
cp "$ROOT/ops/ubuntu/create-admin.sh" "$STAGE/bin/create-admin.sh"

cd "$ROOT/apps/web"
pnpm install --frozen-lockfile >/dev/null && pnpm build >/dev/null
cp -R dist/. "$STAGE/web/"
cp "$ROOT/ops/ubuntu/Caddyfile" "$STAGE/caddy/Caddyfile"
cp "$ROOT"/ops/ubuntu/systemd/* "$STAGE/systemd/"

echo "$VERSION" >"$STAGE/VERSION"
( cd "$STAGE" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum >SHA256SUMS )
TAR="$OUT/thekujie-$VERSION-linux-$ARCH.tar.gz"
COPYFILE_DISABLE=1 tar -C "$OUT/stage" -czf "$TAR" "thekujie-$VERSION"
( cd "$OUT" && sha256sum "$(basename "$TAR")" >"$(basename "$TAR").sha256" )
rm -rf "$OUT/stage"
echo "$TAR"
