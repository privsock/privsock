#!/bin/sh
# Builds the GitLab Pages site into a folder (default: public):
#  - copies website/ and replaces {{PROJECT_URL}} and {{SITE_URL}} by the
#    project's and the site's URLs;
#  - writes release.json, the latest release from the GitLab API, used by
#    app.js for the download links (same origin: no CORS).
#
#   website/build.sh public                       # in the CI (pages job)
#   PROJECT_URL=https://gitlab.com/group/project website/build.sh /tmp/site   # local preview
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=${1:-public}
PROJECT_URL=${PROJECT_URL:-${CI_PROJECT_URL:-https://gitlab.com/privsock/privsock}}
SITE_URL=${SITE_URL:-${CI_PAGES_URL:-https://privsock.gitlab.io/privsock}}
SITE_URL=${SITE_URL%/}

rm -rf "$OUT"
mkdir -p "$OUT"
cp -R "$ROOT/website/." "$OUT/"
# Not part of the site: the build script and the screenshot tooling (screenshots/, see AGENTS.md).
rm -rf "$OUT/build.sh" "$OUT/screenshots"
for f in "$OUT"/*.html; do
  sed -e "s#{{PROJECT_URL}}#$PROJECT_URL#g" -e "s#{{SITE_URL}}#$SITE_URL#g" "$f" > "$f.tmp" && mv "$f.tmp" "$f"
done

# Latest release (the project is public: no token needed). Missing release or
# API error: no release.json, the page links to the releases page instead.
if [ -n "${CI_API_V4_URL:-}" ] && [ -n "${CI_PROJECT_ID:-}" ]; then
  if curl -fsSL "$CI_API_V4_URL/projects/$CI_PROJECT_ID/releases/permalink/latest" -o "$OUT/release.json"; then
    echo "release.json: $(grep -o '"tag_name":"[^"]*"' "$OUT/release.json" | head -1)"
  else
    rm -f "$OUT/release.json"
    echo "no release yet: download links point to the releases page"
  fi
fi
echo "site built in $OUT"
