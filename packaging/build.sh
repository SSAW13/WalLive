#!/usr/bin/env bash
set -euo pipefail
export VERSION=${VERSION:-$(<VERSION)}
if [[ ! $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Expected VERSION in X.Y.Z format" >&2
  exit 1
fi

mkdir -p build dist
target_dir=${CARGO_TARGET_DIR:-target}
cargo build --locked --release --target-dir "$target_dir"
install -m 755 "$target_dir/release/walllive" build/walllive

# ring builds native objects with cc-rs. Use MinGW both there and at link time.
(
  unset C_INCLUDE_PATH LIBRARY_PATH PKG_CONFIG_PATH
  export CC_x86_64_pc_windows_gnu=${WINDOWS_CC:-x86_64-w64-mingw32-gcc}
  export AR_x86_64_pc_windows_gnu=${WINDOWS_AR:-x86_64-w64-mingw32-ar}
  export CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$CC_x86_64_pc_windows_gnu"
  cargo build --locked --release --target x86_64-pc-windows-gnu --target-dir "$target_dir"
)
install -m 755 "$target_dir/x86_64-pc-windows-gnu/release/walllive.exe" build/WallLive.exe

for type in deb rpm; do
  nfpm package -f packaging/nfpm.yaml -p "$type" -t "dist/walllive-$VERSION-amd64.$type"
done
makensis -V2 -DVERSION="$VERSION" packaging/setup.nsi
(
  cd dist
  sha256sum "WallLive-$VERSION-Setup-x64.exe" "walllive-$VERSION-amd64.deb" \
    "walllive-$VERSION-amd64.rpm" > SHA256SUMS
)
