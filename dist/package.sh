#!/usr/bin/env bash
# Builds Chaser.exe and packs it with its notes and licenses into Chaser.zip.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
mkdir -p "$work/Chaser/licenses"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags "-H windowsgui -s -w" -o "$work/Chaser/Chaser.exe" .
sed 's/$/\r/' dist/README.txt > "$work/Chaser/README.txt"
cp LICENSE "$work/Chaser/licenses/Chaser-MIT.txt"
cp licenses/*.txt "$work/Chaser/licenses/"
rm -f Chaser.zip
(cd "$work" && zip -qr - Chaser) > Chaser.zip
rm -rf "$work"
