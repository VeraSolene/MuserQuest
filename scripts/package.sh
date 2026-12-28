#!/usr/bin/env bash
# Build MuserQuest release assets for all supported platforms.
# Requires Go in PATH. Output in dist/:
#   Packages (manual download, kept for compatibility):
#     MuserQuest-<version>-<os>-<arch>.{tar.gz,zip}  + SHA256SUMS-<version>.txt
#   Raw binaries (fetched by the one-line web installer, web/install.sh|ps1):
#     muserquest-<version>-<os>-<arch>[.exe]         + SHA256SUMS-binaries-<version>.txt
# The web installer downloads from $BASE/v<version>/<asset> and verifies
# against $BASE/v<version>/SHA256SUMS-binaries-<version>.txt, so publish the
# raw binaries and that checksum file under a v<version>/ path.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="$(tr -d ' \n' < "$ROOT/VERSION")"
DIST="$ROOT/dist"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
mkdir -p "$DIST" "$STAGE/bin"

# build_one <goos> <goarch> <package:0|1>
build_one() {
  local goos="$1" goarch="$2" make_package="$3"
  local exe="muserquest"
  [ "$goos" = "windows" ] && exe="muserquest.exe"
  local asset="muserquest-$VERSION-$goos-$goarch"
  [ "$goos" = "windows" ] && asset="$asset.exe"
  echo "building $asset"
  (cd "$ROOT" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "-s -w" -o "$STAGE/bin/$asset" .)
  cp "$STAGE/bin/$asset" "$DIST/$asset"
  chmod +x "$DIST/$asset" || true

  [ "$make_package" = "1" ] || return 0
  local name="MuserQuest-$VERSION-$goos-$goarch"
  local dir="$STAGE/$name"
  mkdir -p "$dir/docs"
  cp "$STAGE/bin/$asset" "$dir/$exe"
  cp -R "$ROOT/templates" "$ROOT/examples" "$ROOT/bridge" "$dir/"
  cp "$ROOT/docs/TUTORIAL.md" "$ROOT/docs/WORKFLOW.md" "$dir/docs/"
  cp "$ROOT/README.md" "$ROOT/README.en.md" "$ROOT/LICENSE" "$ROOT/CHANGELOG.md" \
     "$ROOT/CONTRIBUTING.md" "$ROOT/SECURITY.md" "$ROOT/VERSION" \
     "$ROOT/install.sh" "$ROOT/install.ps1" "$ROOT/uninstall.sh" "$ROOT/uninstall.ps1" \
     "$ROOT/go.mod" "$ROOT/main.go" "$ROOT/main_test.go" \
     "$ROOT/proc_unix.go" "$ROOT/proc_windows.go" "$dir/"
  chmod +x "$dir/install.sh" "$dir/uninstall.sh" "$dir/$exe" || true
  if [ "$goos" = "windows" ]; then
    (cd "$STAGE" && zip -qr "$DIST/$name.zip" "$name")
  else
    tar -czf "$DIST/$name.tar.gz" -C "$STAGE" "$name"
  fi
}

build_one darwin arm64 1
build_one darwin amd64 1
build_one windows amd64 1
build_one linux amd64 1
build_one linux arm64 0

(cd "$DIST" && sha256sum \
  "MuserQuest-$VERSION-darwin-arm64.tar.gz" \
  "MuserQuest-$VERSION-darwin-amd64.tar.gz" \
  "MuserQuest-$VERSION-windows-amd64.zip" \
  "MuserQuest-$VERSION-linux-amd64.tar.gz" \
  > "SHA256SUMS-$VERSION.txt")
(cd "$DIST" && sha256sum \
  "muserquest-$VERSION-darwin-arm64" \
  "muserquest-$VERSION-darwin-amd64" \
  "muserquest-$VERSION-linux-amd64" \
  "muserquest-$VERSION-linux-arm64" \
  "muserquest-$VERSION-windows-amd64.exe" \
  > "SHA256SUMS-binaries-$VERSION.txt")
echo "packages and raw binaries written to $DIST"
cat "$DIST/SHA256SUMS-$VERSION.txt" "$DIST/SHA256SUMS-binaries-$VERSION.txt"
