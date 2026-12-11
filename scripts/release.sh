#!/usr/bin/env bash
# Build release artifacts for histdx: source tarball, macOS/Linux tarballs,
# .deb and .rpm packages, and checksums.
#
#   ./scripts/release.sh 0.20.3
#   VERSION=0.20.3 ./scripts/release.sh
#
# Requires Go and nfpm (https://nfpm.goreleaser.com).
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

VERSION=${1:-${VERSION:-}}
if [[ -z "$VERSION" ]]; then
  VERSION=$(git describe --tags --exact-match 2>/dev/null || true)
  VERSION=${VERSION#v}
fi
VERSION=${VERSION:-0.20.3}
VERSION=${VERSION#v}

DIST="$ROOT/dist"
LD_FLAGS="-s -w -X main.version=$VERSION"
NFPMPKG=${NFPMPKG:-nfpm}

if ! command -v "$NFPMPKG" >/dev/null 2>&1; then
  echo "error: nfpm is required (https://nfpm.goreleaser.com)" >&2
  exit 1
fi

if [[ -n "$(git status --porcelain 2>/dev/null)" ]]; then
  echo "warning: working tree is dirty; the source tarball uses HEAD only" >&2
fi

if [[ "${SKIP_TESTS:-0}" != "1" ]]; then
  echo "==> tests"
  CGO_ENABLED=0 go test ./...
fi

rm -rf "$DIST"
mkdir -p "$DIST"

echo "==> source tarball"
git archive --format=tar --prefix="histdx-$VERSION/" \
  -o "$DIST/histdx-$VERSION.tar" HEAD

build_binary() {
  local goos=$1 goarch=$2 out=$3
  echo "==> $goos/$goarch"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -buildvcs=false -ldflags "$LD_FLAGS" -o "$out" .
}

package_files() {
  local dir=$1
  mkdir -p "$dir"
  cp README.md LICENSE "$dir/"
  cp docs/histdx.1 "$dir/"
  mkdir -p "$dir/docs"
  cp docs/*.md "$dir/docs/"
}

for goos in darwin linux; do
  for goarch in amd64 arm64; do
    dir="$DIST/histdx_${VERSION}_${goos}_${goarch}"
    rm -rf "$dir"
    mkdir -p "$dir"
    build_binary "$goos" "$goarch" "$dir/histdx"
    package_files "$dir"
    tar -C "$DIST" -czf "$DIST/histdx_${VERSION}_${goos}_${goarch}.tar.gz" \
      "histdx_${VERSION}_${goos}_${goarch}"
    rm -rf "$dir"
  done
done

echo "==> Linux packages"
for arch in amd64 arm64; do
  case "$arch" in
    amd64) rpmarch=x86_64 ;;
    arm64) rpmarch=aarch64 ;;
    *) rpmarch=$arch ;;
  esac
  build_binary linux "$arch" "$DIST/histdx"

  cfg="$DIST/nfpm-$arch.yaml"
  sed -e "s/^arch: .*/arch: $arch/" -e "s/^version: .*/version: $VERSION/" \
    packaging/nfpm.yaml > "$cfg"

  "$NFPMPKG" package --config "$cfg" --packager deb --target "$DIST"
  "$NFPMPKG" package --config "$cfg" --packager rpm --target "$DIST"
  rm -f "$cfg"
done
rm -f "$DIST/histdx"

echo "==> checksums"
if command -v shasum >/dev/null 2>&1; then
  (cd "$DIST" && shasum -a 256 histdx-*.tar histdx_*.tar.gz histdx_*.deb histdx-*.rpm > checksums.txt)
else
  (cd "$DIST" && sha256sum histdx-*.tar histdx_*.tar.gz histdx_*.deb histdx-*.rpm > checksums.txt)
fi

SOURCE_SHA=$( (cd "$DIST" && { shasum -a 256 "histdx-$VERSION.tar" 2>/dev/null || sha256sum "histdx-$VERSION.tar"; }) | awk '{print $1}')
echo
echo "==> artifacts"
ls -1 "$DIST"
echo
echo "source tarball sha256: $SOURCE_SHA"
echo "Homebrew url: https://github.com/devinatencio/histdx/releases/download/v$VERSION/histdx-$VERSION.tar"
echo "Homebrew tap: ./scripts/update-homebrew.sh $VERSION"
