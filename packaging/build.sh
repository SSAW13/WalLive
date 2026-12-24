#!/usr/bin/env bash
set -euo pipefail
export VERSION=${VERSION:-$(<VERSION)}
if [[ ! $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Expected VERSION in X.Y.Z format" >&2
  exit 1
fi
mkdir -p build dist
export CGO_ENABLED=1 GOARCH=amd64
GOOS=linux go build -tags x11 -trimpath -ldflags="-s -w" -o build/walllive .
(unset C_INCLUDE_PATH LIBRARY_PATH PKG_CONFIG_PATH; GOOS=windows CC=${WINDOWS_CC:-x86_64-w64-mingw32-gcc} go build -trimpath -ldflags="-s -w -H=windowsgui -extldflags=-static" -o build/WallLive.exe .)
for type in deb rpm; do
  nfpm package -f packaging/nfpm.yaml -p "$type" -t "dist/walllive-$VERSION-amd64.$type"
done
makensis -V2 -DVERSION="$VERSION" packaging/setup.nsi
(cd dist && sha256sum ./*.exe ./*.deb ./*.rpm > SHA256SUMS)
