#!/bin/sh
# Builds the presentation site into a folder (default: public), for GitLab
# Pages (the reference site) or GitHub Pages (the mirror):
#  - copies website/ and replaces the placeholders of the pages:
#      {{PROJECT_URL}}    the project (source code, issues);
#      {{SITE_URL}}       this site;
#      {{RELEASES_URL}}   the releases page (GitLab: <project>/-/releases,
#                         GitHub: <project>/releases);
#      {{FILES_URL}}      the files of the default branch (GitLab:
#                         <project>/-/blob/main, GitHub: <project>/blob/main);
#      {{CANONICAL_URL}}  the reference site for search engines (the GitLab
#                         one, also on the GitHub mirror: no duplicate content);
#  - writes release.json, the latest release, used by app.js for the download
#    links (same origin: no CORS). GitLab: its releases API, as is. GitHub
#    (GITHUB_REPOSITORY set): its releases API, converted by jq to the fields
#    app.js reads (tag_name, released_at, _links.self, assets.links[].url).
#
#   website/build.sh public                       # GitLab CI (pages job)
#   GITHUB_REPOSITORY=privsock/privsock website/build.sh public   # GitHub Actions (pages.yml)
#   PROJECT_URL=https://gitlab.com/group/project website/build.sh /tmp/site   # local preview
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=${1:-public}
GITLAB_SITE=https://privsock.gitlab.io/privsock

if [ -n "${GITHUB_REPOSITORY:-}" ]; then
  OWNER=${GITHUB_REPOSITORY%%/*}
  REPO=${GITHUB_REPOSITORY#*/}
  PROJECT_URL=${PROJECT_URL:-https://github.com/$GITHUB_REPOSITORY}
  SITE_URL=${SITE_URL:-https://$OWNER.github.io/$REPO}
  RELEASES_URL=${RELEASES_URL:-$PROJECT_URL/releases}
  FILES_URL=${FILES_URL:-$PROJECT_URL/blob/main}
else
  PROJECT_URL=${PROJECT_URL:-${CI_PROJECT_URL:-https://gitlab.com/privsock/privsock}}
  SITE_URL=${SITE_URL:-${CI_PAGES_URL:-$GITLAB_SITE}}
  RELEASES_URL=${RELEASES_URL:-$PROJECT_URL/-/releases}
  FILES_URL=${FILES_URL:-$PROJECT_URL/-/blob/main}
fi
SITE_URL=${SITE_URL%/}
CANONICAL_URL=${CANONICAL_URL:-$GITLAB_SITE}
CANONICAL_URL=${CANONICAL_URL%/}

rm -rf "$OUT"
mkdir -p "$OUT"
cp -R "$ROOT/website/." "$OUT/"
# Not part of the site: the build script and the screenshot tooling (screenshots/, see AGENTS.md).
rm -rf "$OUT/build.sh" "$OUT/screenshots"
for f in "$OUT"/*.html; do
  sed -e "s#{{PROJECT_URL}}#$PROJECT_URL#g" -e "s#{{SITE_URL}}#$SITE_URL#g" \
      -e "s#{{RELEASES_URL}}#$RELEASES_URL#g" -e "s#{{FILES_URL}}#$FILES_URL#g" \
      -e "s#{{CANONICAL_URL}}#$CANONICAL_URL#g" "$f" > "$f.tmp" && mv "$f.tmp" "$f"
done

# Latest release (public project: no token needed). Missing release or API
# error: no release.json, the page links to the releases page instead.
norelease() {
  rm -f "$OUT/release.json"
  echo "no release yet: download links point to the releases page"
}
if [ -n "${GITHUB_REPOSITORY:-}" ]; then
  if curl -fsSL -H "Accept: application/vnd.github+json" \
       "https://api.github.com/repos/$GITHUB_REPOSITORY/releases/latest" -o "$OUT/release.github.json" &&
     jq '{tag_name, released_at: .published_at, _links: {self: .html_url},
          assets: {links: [.assets[] | {name, url: .browser_download_url}]}}' \
       "$OUT/release.github.json" > "$OUT/release.json"; then
    echo "release.json: $(jq -r .tag_name "$OUT/release.json")"
  else
    norelease
  fi
  rm -f "$OUT/release.github.json"
elif [ -n "${CI_API_V4_URL:-}" ] && [ -n "${CI_PROJECT_ID:-}" ]; then
  if curl -fsSL "$CI_API_V4_URL/projects/$CI_PROJECT_ID/releases/permalink/latest" -o "$OUT/release.json"; then
    echo "release.json: $(grep -o '"tag_name":"[^"]*"' "$OUT/release.json" | head -1)"
  else
    norelease
  fi
fi
echo "site built in $OUT"
