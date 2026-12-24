#!/bin/sh
# Builds the application with the version of the git commit:
#  - shown in the application: "v1.0.5" on a tagged commit, "v1.0.5-2-g1bd5186"
#    after it, "-dirty" when the working tree has uncommitted changes;
#  - in the bundle / executable metadata (Info.plist, Windows version info),
#    which must be numeric: "1.0.5", from the latest tag ("0.0.0" without tag).
# Output in build/bin: "Privilege Socket.app" (macOS), privsock.exe (Windows),
# privsock (Linux). TAGS overrides the build tags (default: freerdp, plus gtk3
# on Linux).
#   scripts/build.sh                          # current platform, embedded RDP
#   scripts/build.sh -platform windows/amd64  # from Linux: mingw-w64, libfreerdp
#                                             # of TARGET=windows-amd64 scripts/build-freerdp.sh
#   scripts/build.sh -platform linux/amd64    # from Linux ARM64: cross toolchain, libfreerdp
#                                             # of TARGET=linux-amd64 scripts/build-freerdp.sh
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

GOOS=$(go env GOOS)
GOARCH=$(go env GOARCH)
HOSTARCH=$GOARCH
case " $* " in
  *" -platform windows/amd64 "*|*" -platform windows "*) GOOS=windows GOARCH=amd64 ;;
  *" -platform linux/amd64 "*) GOOS=linux GOARCH=amd64 ;;
  *" -platform linux/arm64 "*) GOOS=linux GOARCH=arm64 ;;
esac

WAILS3=$(command -v wails3 || echo "$(go env GOPATH)/bin/wails3")
BIN=build/bin
mkdir -p "$BIN"

# 1. Bindings (frontend/bindings, not committed) and frontend. The generator
#    only reads the Go sources: without cgo, for any target.
CGO_ENABLED=0 GOOS=$GOOS "$WAILS3" generate bindings -ts -i -names -silent
(cd frontend && npm install --no-audit --no-fund --loglevel=error && npm run build)

# 2. Platform specifics.
TAGS_DEFAULT="freerdp"
LDFLAGS="-s -w -X privsock/internal/app.Version=$VERSION"
EXT=""
case "$GOOS" in
  linux)
    TAGS_DEFAULT="freerdp gtk3"
    if [ "$GOARCH" = amd64 ] && [ "$HOSTARCH" != amd64 ]; then
      # Linux x64 from another Linux (the ARM CI runner): Debian's cross
      # toolchain, the amd64 multiarch packages and the libfreerdp of
      # TARGET=linux-amd64 scripts/build-freerdp.sh.
      export CGO_ENABLED=1 CC=x86_64-linux-gnu-gcc CXX=x86_64-linux-gnu-g++
      export FREERDP_PREFIX="$ROOT/third_party/freerdp-linux-amd64" FREERDP_OS=linux-amd64
    elif [ "$GOARCH" != "$HOSTARCH" ]; then
      echo "build Linux $GOARCH depuis $HOSTARCH non pris en charge" >&2
      exit 1
    fi
    ;;
  darwin)
    # Same minimum macOS as libfreerdp (scripts/build-freerdp.sh).
    export MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-12.0}
    export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
    export CGO_LDFLAGS="${CGO_LDFLAGS:-} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
    ;;
  windows)
    EXT=.exe
    LDFLAGS="$LDFLAGS -H windowsgui"
    case "$(uname -s)" in
      MINGW*|MSYS*|CYGWIN*) ;;
      *)
        # Cross-compilation with mingw-w64, fully static (no MinGW DLL next
        # to the executable).
        export CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++
        export FREERDP_PREFIX="$ROOT/third_party/freerdp-windows-amd64" FREERDP_OS=windows
        # No C11 <threads.h> in Debian's mingw-w64 (see scripts/build-freerdp.sh);
        # FREERDP_EXPORTS: FreeRDP's headers otherwise expect its DLLs.
        export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -D__STDC_NO_THREADS__ -DFREERDP_EXPORTS"
        LDFLAGS="$LDFLAGS -extldflags=-static"
        ;;
    esac
    # Icon, manifest and version information, linked from a .syso resource.
    TMP=$(mktemp -d)
    sed "s/@VERSION@/$NUMERIC/g" build/windows/info.json > "$TMP/info.json"
    sed "s/@VERSION@/$NUMERIC/g" build/windows/privsock.exe.manifest > "$TMP/privsock.exe.manifest"
    "$WAILS3" generate syso -arch amd64 -icon build/windows/icon.ico \
      -manifest "$TMP/privsock.exe.manifest" -info "$TMP/info.json" -out privsock_windows_amd64.syso
    rm -rf "$TMP"
    trap 'rm -f "$ROOT/privsock_windows_amd64.syso"' EXIT INT TERM
    ;;
esac

# Static libfreerdp built by scripts/build-freerdp.sh, unless PKG_CONFIG is set.
if [ -z "$PKG_CONFIG" ] && [ -d "${FREERDP_PREFIX:-$ROOT/third_party/freerdp}" ]; then
  export PKG_CONFIG="$ROOT/scripts/pkg-config-static"
fi

# 3. Executable.
echo "Version $VERSION (métadonnées $NUMERIC), $GOOS/$GOARCH"
GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -tags "production ${TAGS:-$TAGS_DEFAULT}" -ldflags "$LDFLAGS" -o "$BIN/privsock$EXT" .

# 4. macOS bundle.
if [ "$GOOS" = darwin ]; then
  APP="$BIN/Privilege Socket.app"
  rm -rf "$APP"
  mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
  mv "$BIN/privsock" "$APP/Contents/MacOS/privsock"
  sed "s/@VERSION@/$NUMERIC/g" build/darwin/Info.plist > "$APP/Contents/Info.plist"
  "$WAILS3" generate icons -input build/appicon.png -macfilename "$APP/Contents/Resources/icons.icns" \
    -windowsfilename "$(mktemp -d)/icon.ico" >/dev/null
  # Ad hoc signature: required on Apple Silicon (the bundle is not notarized).
  codesign --force --deep --sign - "$APP"
  echo "Built $APP"
else
  echo "Built $BIN/privsock$EXT"
fi
