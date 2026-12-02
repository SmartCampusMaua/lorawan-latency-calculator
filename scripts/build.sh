#!/usr/bin/env bash
# Cross-compiles lorawan-latency-calculator for linux/darwin/windows on
# amd64/arm64 and writes the binaries to ./dist.
set -euo pipefail

cd "$(dirname "$0")/.."

VERSION="${1:-dev}"
OUT_DIR="dist"
PKG="./cmd/lorawan-latency-calculator"

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"

platforms=(
  "linux amd64"
  "linux arm64"
  "darwin amd64"
  "darwin arm64"
  "windows amd64"
  "windows arm64"
)

for platform in "${platforms[@]}"; do
  read -r goos goarch <<<"$platform"
  ext=""
  if [ "$goos" = "windows" ]; then
    ext=".exe"
  fi
  name="lorawan-latency-calculator_${VERSION}_${goos}_${goarch}${ext}"
  echo "building $name"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 go build -o "$OUT_DIR/$name" "$PKG"
done

echo "done: $OUT_DIR/"
ls -lh "$OUT_DIR"
