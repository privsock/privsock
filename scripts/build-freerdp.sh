#!/usr/bin/env bash
# Builds a minimal, static libfreerdp (client only) to embed in the
# application: no FreeRDP binary nor shared library is needed at runtime.
#
#   scripts/build-freerdp.sh            # installs into third_party/freerdp
#   wails build -tags freerdp           # PKG_CONFIG is set by scripts/pkg-config-static
#
# H.264 (RDP GFX AVC420/AVC444) is decoded by OpenH264, built statically too:
# compared to RemoteFX it divides the bandwidth used through the PAM gateway.
#
# Requirements: cmake, ninja, make, a C/C++ compiler, OpenSSL development files
# (macOS: brew install cmake ninja openssl@3 ; Debian/Ubuntu: apt install
# cmake ninja-build nasm libssl-dev zlib1g-dev).
set -euo pipefail

FREERDP_VERSION="${FREERDP_VERSION:-3.32.2}"
OPENH264_VERSION="${OPENH264_VERSION:-2.6.0}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PREFIX="${PREFIX:-$ROOT/third_party/freerdp}"
WORK="${WORK:-$ROOT/third_party/build}"
mkdir -p "$WORK" "$PREFIX"

SRC="$WORK/FreeRDP-$FREERDP_VERSION"
if [ ! -d "$SRC" ]; then
  curl -fsSL "https://github.com/FreeRDP/FreeRDP/archive/refs/tags/$FREERDP_VERSION.tar.gz" | tar xz -C "$WORK"
fi

# Patches applied to FreeRDP (idempotent), see scripts/patches/*.patch:
#  - freerdp-rdg-nonblocking-read: through an RD Gateway, FreeRDP 3.32 waits for
#    the next server packet when polled with no data, freezing the session
#    thread (and the input) for seconds. The fix returns immediately instead.
for p in "$ROOT"/scripts/patches/freerdp-*.patch; do
  # Already applied if it can be reverted cleanly.
  if ! patch -d "$SRC" -p1 -R --dry-run --silent -f < "$p" >/dev/null 2>&1; then
    patch -d "$SRC" -p1 --silent < "$p"
    echo "patch appliqué : $(basename "$p")"
  fi
done

# ---- OpenH264 (static)
H264="$WORK/openh264-$OPENH264_VERSION"
if [ ! -d "$H264" ]; then
  curl -fsSL "https://github.com/cisco/openh264/archive/refs/tags/v$OPENH264_VERSION.tar.gz" | tar xz -C "$WORK"
fi
H264_OPTS=(PREFIX="$PREFIX")
if [ "$(uname -s)" = Darwin ]; then
  H264_OPTS+=(OS=darwin ARCH="$(uname -m)" CFLAGS="-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET:-12.0}"
              LDFLAGS="-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET:-12.0}")
fi
make -C "$H264" -j"$(getconf _NPROCESSORS_ONLN)" "${H264_OPTS[@]}" install-static
# Relocatable, like FreeRDP's own .pc files: the project folder may move.
sed -i.bak 's#^prefix=.*#prefix=${pcfiledir}/../..#; s#^libdir=.*#libdir=${prefix}/lib#' "$PREFIX/lib/pkgconfig/openh264.pc" && rm -f "$PREFIX/lib/pkgconfig/openh264.pc.bak"

EXTRA=()
case "$(uname -s)" in
  Darwin)
    OPENSSL="$(brew --prefix openssl@3)"
    EXTRA+=(-DCMAKE_OSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-12.0}"
            -DOPENSSL_ROOT_DIR="$OPENSSL" -DOPENSSL_USE_STATIC_LIBS=ON
            -DWITH_CLIENT_MAC=OFF)
    ;;
  Linux)
    EXTRA+=(-DOPENSSL_USE_STATIC_LIBS=ON)
    ;;
esac

cmake -S "$SRC" -B "$WORK/out" -G Ninja \
  -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_INSTALL_PREFIX="$PREFIX" \
  -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
  -DBUILD_SHARED_LIBS=OFF \
  -DBUILD_TESTING=OFF \
  -DWITH_CLIENT=ON -DWITH_CLIENT_COMMON=ON -DWITH_CLIENT_CHANNELS=ON \
  -DWITH_CLIENT_SDL=OFF -DWITH_CLIENT_SDL2=OFF -DWITH_CLIENT_SDL3=OFF \
  -DWITH_X11=OFF -DWITH_WAYLAND=OFF \
  -DWITH_SERVER=OFF -DWITH_SAMPLE=OFF -DWITH_PROXY=OFF -DWITH_SHADOW=OFF \
  -DWITH_PLATFORM_SERVER=OFF -DWITH_WINPR_TOOLS=OFF -DWITH_MANPAGES=OFF \
  -DWITH_FFMPEG=OFF -DWITH_DSP_FFMPEG=OFF -DWITH_SWSCALE=OFF -DWITH_CAIRO=OFF \
  -DWITH_CUPS=OFF -DWITH_PULSE=OFF -DWITH_ALSA=OFF -DWITH_OSS=OFF \
  -DWITH_PCSC=OFF -DWITH_PKCS11=OFF -DWITH_SMARTCARD_EMULATE=OFF \
  -DWITH_KRB5=OFF -DWITH_FUSE=OFF -DWITH_URIPARSER=OFF -DWITH_WEBVIEW=OFF \
  -DWITH_JSON_DISABLED=ON -DWITH_OPUS=OFF -DWITH_FAAD2=OFF -DWITH_FAAC=OFF \
  -DWITH_SOXR=OFF -DWITH_LAME=OFF -DWITH_GSM=OFF -DWITH_JPEG=OFF \
  -DWITH_OPENH264=ON -DWITH_OPENH264_LOADING=OFF -DCMAKE_PREFIX_PATH="$PREFIX" \
  -DWITH_TIMEZONE_ICU=OFF -DWITH_UNICODE_BUILTIN=ON \
  -DCHANNEL_URBDRC=OFF -DWITH_LIBUSB=OFF \
  "${EXTRA[@]}"
cmake --build "$WORK/out"
cmake --install "$WORK/out"
echo "libfreerdp statique installée dans $PREFIX"
