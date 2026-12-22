#!/usr/bin/env sh
# Build the frontend and cross-compile backend binaries into dist/.
# The version is injected as yy.MM.DD (current date).
set -eu

cd "$(dirname "$0")"

VERSION="${VERSION:-$(date +%y.%m.%d)}"
OUT_DIR="dist"

if [ "${SKIP_WEB:-0}" != "1" ]; then
  echo "==> Building frontend..."
  (cd web && pnpm run build)
fi

mkdir -p "$OUT_DIR"

build_target() {
  goos="$1"
  goarch="$2"
  out="$OUT_DIR/gitage-${goos}-${goarch}"
  if [ "$goos" = "windows" ]; then
    out="${out}.exe"
  fi
  echo "==> Building $goos/$goarch (version $VERSION)..."
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -ldflags "-X main.Version=$VERSION" -o "$out" ./cmd/gitage
}

build_target windows amd64
build_target linux amd64

echo "==> Build complete (version $VERSION):"
echo "    $OUT_DIR/gitage-windows-amd64.exe"
echo "    $OUT_DIR/gitage-linux-amd64"
