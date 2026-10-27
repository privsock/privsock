#!/usr/bin/env bash
# Windows build for the GitLab CI, run in an MSYS2 UCRT64 shell (see
# .gitlab-ci.yml): FreeRDP comes from the MSYS2 package and its DLLs are
# shipped next to the executable.
set -euo pipefail
git config --global --add safe.directory '*'
VERSION=${CI_COMMIT_TAG:-$(git describe --tags --always)}
go install "github.com/wailsapp/wails/v2/cmd/wails@${WAILS_VERSION:-v2.17.0}"
export PATH="$(cygpath -u "$(go env GOPATH)")/bin:$PATH"

PKG_CONFIG=pkg-config scripts/build.sh -platform windows/amd64
ldd build/bin/pam-desktop-manager.exe | awk '/ucrt64/ {print $3}' | xargs -I{} cp {} build/bin/

mkdir -p dist
(cd build/bin && zip -qr "../../dist/pam-desktop-manager-${VERSION}-windows-amd64.zip" .)
