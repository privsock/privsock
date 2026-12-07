#!/bin/sh
# Regenerates the website screenshots (website/assets/screens/*.webp) from the
# demo build of the real interface, with fictional data (frontend/demo):
#  1. generates the Wails bindings if missing (they are not committed);
#  2. builds the demo (frontend/vite.demo.config.ts) into a temporary folder;
#  3. serves it on 127.0.0.1, captures every scene in WebKit (dark and light),
#     then stops the server.
#
#   website/screenshots/capture.sh                 # every scene, both themes
#   website/screenshots/capture.sh rdp ssh         # some scenes
#   website/screenshots/capture.sh home --theme dark
#
# Needs Node.js, python3 (static server) and, for the bindings, wails3
# (CGO_ENABLED=0 go install github.com/wailsapp/wails/v3/cmd/wails3@<go.mod version>).
# cwebp (libwebp) is used when present, otherwise Chromium encodes the WebP.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
PORT=${PORT:-5198}

if [ ! -f "$ROOT/frontend/bindings/privsock/internal/app/app.ts" ]; then
  echo "generating the Wails bindings"
  WAILS=$(command -v wails3 || echo "$HOME/go/bin/wails3")
  (cd "$ROOT" && CGO_ENABLED=0 "$WAILS" generate bindings -ts -i -names)
fi
[ -d "$ROOT/frontend/node_modules" ] || (cd "$ROOT/frontend" && npm ci --no-audit --no-fund)
[ -d "$HERE/node_modules/playwright" ] || (cd "$HERE" && npm ci --no-audit --no-fund)
# No-op when the browsers of the pinned Playwright release are already cached.
(cd "$HERE" && npx --no-install playwright install webkit chromium >/dev/null)

OUT=$(mktemp -d "${TMPDIR:-/tmp}/privsock-demo.XXXXXX")
SERVER=""
cleanup() {
  [ -n "$SERVER" ] && kill "$SERVER" 2>/dev/null || true
  rm -rf "$OUT"
}
trap cleanup EXIT INT TERM

echo "building the demo"
(cd "$ROOT/frontend" && npx --no-install vite build --config vite.demo.config.ts --outDir "$OUT" --emptyOutDir --logLevel warn)

python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$OUT" >/dev/null 2>&1 &
SERVER=$!
i=0
until curl -fs "http://127.0.0.1:$PORT/index.html" >/dev/null 2>&1; do
  i=$((i + 1))
  [ $i -gt 50 ] && { echo "the demo server did not start" >&2; exit 1; }
  sleep 0.1
done

DEMO_URL="http://127.0.0.1:$PORT/index.html" node "$HERE/capture.mjs" "$@"
echo "screenshots in website/assets/screens/"
