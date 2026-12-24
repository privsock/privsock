#!/usr/bin/env bash
# Builds a minimal, static libfreerdp (client only) to embed in the
# application: no FreeRDP binary nor shared library is needed at runtime.
#
#   scripts/build-freerdp.sh            # installs into third_party/freerdp
#   scripts/build.sh                    # PKG_CONFIG is set to scripts/pkg-config-static
#
# TARGET=windows-amd64 cross-compiles for Windows from Linux with mingw-w64
# (into third_party/freerdp-windows-amd64), OpenSSL included.
# TARGET=linux-amd64 cross-compiles for Linux x64 from another Linux (the ARM
# CI runner), into third_party/freerdp-linux-amd64, with Debian's cross
# toolchain and the amd64 development packages (multiarch):
#   dpkg --add-architecture amd64 && apt update
#   apt install crossbuild-essential-amd64 libssl-dev:amd64 zlib1g-dev:amd64
#
# H.264 (RDP GFX AVC420/AVC444) is decoded by OpenH264, built statically too:
# compared to RemoteFX it divides the bandwidth used through the PAM gateway.
#
# Requirements: cmake, ninja, make, a C/C++ compiler, OpenSSL development files
# (macOS: brew install cmake ninja openssl@3 ; Debian/Ubuntu: apt install
# cmake ninja-build nasm libssl-dev zlib1g-dev ; Windows cross-compilation:
# apt install cmake ninja-build nasm perl mingw-w64).
set -euo pipefail

FREERDP_VERSION="${FREERDP_VERSION:-3.32.2}"
OPENH264_VERSION="${OPENH264_VERSION:-2.6.0}"
OPENSSL_VERSION="${OPENSSL_VERSION:-3.5.4}"
TARGET="${TARGET:-}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PREFIX="${PREFIX:-$ROOT/third_party/freerdp${TARGET:+-$TARGET}}"
WORK="${WORK:-$ROOT/third_party/build${TARGET:+-$TARGET}}"
mkdir -p "$WORK" "$PREFIX"
JOBS="$(getconf _NPROCESSORS_ONLN)"

case "$TARGET" in
  "") ;;
  windows-amd64) MINGW=x86_64-w64-mingw32 ;;
  linux-amd64) CROSS=x86_64-linux-gnu ;;
  *) echo "cible non prise en charge : $TARGET (windows-amd64, linux-amd64)" >&2; exit 1 ;;
esac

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
if [ -n "${MINGW:-}" ]; then
  H264_OPTS+=(OS=mingw_nt ARCH=x86_64 CC="$MINGW-gcc" CXX="$MINGW-g++" AR="$MINGW-ar")
elif [ -n "${CROSS:-}" ]; then
  H264_OPTS+=(OS=linux ARCH=x86_64 CC="$CROSS-gcc" CXX="$CROSS-g++" AR="$CROSS-ar")
elif [ "$(uname -s)" = Darwin ]; then
  H264_OPTS+=(OS=darwin ARCH="$(uname -m)" CFLAGS="-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET:-12.0}"
              LDFLAGS="-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET:-12.0}")
fi
make -C "$H264" -j"$JOBS" "${H264_OPTS[@]}" install-static
# Relocatable, like FreeRDP's own .pc files: the project folder may move.
sed -i.bak 's#^prefix=.*#prefix=${pcfiledir}/../..#; s#^libdir=.*#libdir=${prefix}/lib#' "$PREFIX/lib/pkgconfig/openh264.pc" && rm -f "$PREFIX/lib/pkgconfig/openh264.pc.bak"

# ---- OpenSSL (static), Windows only: the other platforms link the system /
# Homebrew static archives.
if [ -n "${MINGW:-}" ] && [ ! -f "$PREFIX/lib/libcrypto.a" ]; then
  SSL="$WORK/openssl-$OPENSSL_VERSION"
  if [ ! -d "$SSL" ]; then
    curl -fsSL "https://github.com/openssl/openssl/releases/download/openssl-$OPENSSL_VERSION/openssl-$OPENSSL_VERSION.tar.gz" | tar xz -C "$WORK"
  fi
  (cd "$SSL" && ./Configure mingw64 no-shared no-tests no-docs no-apps \
     --cross-compile-prefix="$MINGW-" --prefix="$PREFIX" --libdir=lib \
   && make -j"$JOBS" build_libs && make install_dev)
fi

EXTRA=()
if [ -n "${MINGW:-}" ]; then
  cat > "$WORK/mingw.cmake" <<EOF
set(CMAKE_SYSTEM_NAME Windows)
set(CMAKE_SYSTEM_PROCESSOR x86_64)
set(CMAKE_C_COMPILER $MINGW-gcc)
set(CMAKE_CXX_COMPILER $MINGW-g++)
set(CMAKE_RC_COMPILER $MINGW-windres)
# Debian's mingw-w64 has no C11 <threads.h>: FreeRDP then uses __thread. GCC 14
# rejects DWORD* for UINT32* (same size on Windows) in a few FreeRDP calls.
set(CMAKE_C_FLAGS_INIT "-D__STDC_NO_THREADS__ -Wno-error=incompatible-pointer-types")
set(CMAKE_FIND_ROOT_PATH /usr/$MINGW $PREFIX)
set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)
set(CMAKE_FIND_ROOT_PATH_MODE_LIBRARY ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_INCLUDE ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_PACKAGE ONLY)
EOF
  EXTRA+=(-DCMAKE_TOOLCHAIN_FILE="$WORK/mingw.cmake"
          -DOPENSSL_ROOT_DIR="$PREFIX" -DOPENSSL_USE_STATIC_LIBS=ON -DUSE_UNWIND=OFF
          -DWITH_CLIENT_WINDOWS=OFF)
fi
if [ -n "${CROSS:-}" ]; then
  # The amd64 libraries of the multiarch packages (/usr/lib/x86_64-linux-gnu),
  # never the host's: pkg-config and CMake both look there only.
  export PKG_CONFIG_LIBDIR="$PREFIX/lib/pkgconfig:/usr/lib/$CROSS/pkgconfig:/usr/share/pkgconfig"
  cat > "$WORK/cross.cmake" <<EOF
set(CMAKE_SYSTEM_NAME Linux)
set(CMAKE_SYSTEM_PROCESSOR x86_64)
set(CMAKE_C_COMPILER $CROSS-gcc)
set(CMAKE_CXX_COMPILER $CROSS-g++)
set(CMAKE_LIBRARY_ARCHITECTURE $CROSS)
set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)
EOF
  EXTRA+=(-DCMAKE_TOOLCHAIN_FILE="$WORK/cross.cmake")
fi
case "${MINGW:+cross-}$(uname -s)" in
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

# CMAKE_INTERPROCEDURAL_OPTIMIZATION=OFF: FreeRDP enables LTO when the compiler
# supports it, which puts GCC LTO sections / LLVM bitcode in the static
# archives; recent Go releases refuse such archives in pkg-config --libs
# ("disallowed LTO section", a linker plugin could run).
# USE_VERSION_FROM_GIT_TAG=OFF: the sources sit inside this project's git
# repository, whose tag (v1.1.3…) FreeRDP would take for its own version on a
# tagged commit (freerdp1.pc instead of freerdp3.pc).
cmake -S "$SRC" -B "$WORK/out" -G Ninja \
  -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_INTERPROCEDURAL_OPTIMIZATION=OFF \
  -DUSE_VERSION_FROM_GIT_TAG=OFF \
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
if [ -n "${MINGW:-}" ]; then
  # On Windows the channel archives land in the prefix root, not in the
  # plugin directory of the .pc files.
  mkdir -p "$PREFIX/lib/freerdp3"
  for f in "$PREFIX"/lib*-common.a "$PREFIX"/objects-*; do
    [ -e "$f" ] && rm -rf "$PREFIX/lib/freerdp3/$(basename "$f")" && mv "$f" "$PREFIX/lib/freerdp3/"
  done
fi
echo "libfreerdp statique installée dans $PREFIX"
