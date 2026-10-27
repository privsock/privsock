#!/bin/sh
# Builds the application with the version of the git commit:
#  - shown in the application: "v1.0.5" on a tagged commit, "v1.0.5-2-g1bd5186"
#    after it, "-dirty" when the working tree has uncommitted changes;
#  - in the bundle / executable metadata (Info.plist, Windows version info),
#    which must be numeric: "1.0.5", from the latest tag ("0.0.0" without tag).
# Extra arguments go to wails build; TAGS overrides the build tags.
#   scripts/build.sh                          # plateforme courante, RDP intégré
#   TAGS="freerdp webkit2_41" scripts/build.sh -platform linux/amd64
set -e
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
TAG=$(git describe --tags --abbrev=0 2>/dev/null || true)
NUMERIC=$(printf '%s' "$TAG" | sed -nE 's/^[^0-9]*([0-9]+(\.[0-9]+){0,2}).*/\1/p')
case "$NUMERIC" in
  "") NUMERIC=0.0.0 ;;
  *.*.*) ;;
  *.*) NUMERIC=$NUMERIC.0 ;;
  *) NUMERIC=$NUMERIC.0.0 ;;
esac

# Static libfreerdp built by scripts/build-freerdp.sh, unless PKG_CONFIG is set
# (Windows CI: MSYS2 FreeRDP package).
if [ -z "$PKG_CONFIG" ] && [ -d "$ROOT/third_party/freerdp" ]; then
  export PKG_CONFIG="$ROOT/scripts/pkg-config-static"
fi
WAILS=$(command -v wails || echo "$(go env GOPATH)/bin/wails")

# wails.json carries the metadata version: set for the build, then restored
# (the version above was computed before, so the tree is not seen as dirty).
cp wails.json wails.json.orig
trap 'mv wails.json.orig wails.json' EXIT INT TERM
sed -E "s/(\"productVersion\"[[:space:]]*:[[:space:]]*\")[^\"]*\"/\1$NUMERIC\"/" wails.json.orig > wails.json

echo "Version $VERSION (métadonnées $NUMERIC)"
"$WAILS" build -clean -tags "${TAGS:-freerdp}" -ldflags "-X main.Version=$VERSION" "$@"
