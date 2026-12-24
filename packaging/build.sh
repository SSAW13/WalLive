#!/usr/bin/env bash
set -euo pipefail
export VERSION=${VERSION:-0.1.0}
mkdir -p build dist
export CGO_ENABLED=0 GOARCH=amd64
GOOS=linux go build -trimpath -ldflags="-s -w" -o build/walllive .
GOOS=windows go build -trimpath -ldflags="-s -w -H=windowsgui" -o build/WallLive.exe .
for type in deb rpm; do
  nfpm package -f packaging/nfpm.yaml -p "$type" -t "dist/walllive-$VERSION-amd64.$type"
done
makensis -V2 -DVERSION="$VERSION" packaging/setup.nsi
(cd dist && sha256sum ./*.exe ./*.deb ./*.rpm > SHA256SUMS)
