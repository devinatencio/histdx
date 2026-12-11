#!/usr/bin/env bash
# Update the Homebrew tap formula after a GitHub release has been published.
#
#   ./scripts/update-homebrew.sh 0.19.1
#   TAP_DIR=/path/to/homebrew-tap ./scripts/update-homebrew.sh 0.19.1
#
# It downloads the source tarball attached to the release, computes its
# sha256, and rewrites Formula/histdx.rb. Commit and push the tap afterwards.
set -euo pipefail

VERSION=${1:-}
if [[ -z "$VERSION" ]]; then
  echo "usage: $0 <version>   (for example: $0 0.19.1)" >&2
  exit 1
fi
VERSION=${VERSION#v}

TAP_DIR=${TAP_DIR:-"$HOME/Documents/Git/public/homebrew-tap"}
FORMULA="$TAP_DIR/Formula/histdx.rb"
URL=${URL:-"https://github.com/devinatencio/histdx/releases/download/v$VERSION/histdx-$VERSION.tar"}

if [[ ! -f "$FORMULA" ]]; then
  echo "error: formula not found at $FORMULA (set TAP_DIR)" >&2
  exit 1
fi

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
echo "==> downloading $URL"
curl -fsSL "$URL" -o "$tmp"

if command -v shasum >/dev/null 2>&1; then
  SHA=$(shasum -a 256 "$tmp" | awk '{print $1}')
else
  SHA=$(sha256sum "$tmp" | awk '{print $1}')
fi

sed -i.bak -E "s#^  url .*#  url \"$URL\"#" "$FORMULA"
sed -i.bak -E "s#^  sha256 .*#  sha256 \"$SHA\"#" "$FORMULA"
rm -f "$FORMULA.bak"

echo "==> $FORMULA"
grep -E '^  (url|sha256) ' "$FORMULA"
echo
echo "Next:"
echo "  cd \"$TAP_DIR\" && git diff && git commit -am 'histdx $VERSION' && git push"
