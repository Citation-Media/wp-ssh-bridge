#!/usr/bin/env bash
# Install the pinned compiler into an isolated CI or container directory.
set -euo pipefail
version=0.0.28
grep -Fq "toolchain: \"$version\"" blood/package.blood
case "$(uname -s)-$(uname -m)" in
    Linux-x86_64)
        platform=linux-x86_64
        sha=6722f48ec0407017595c0539682077132385607710f1657e3766884a6483365b ;;
    Linux-aarch64)
        platform=linux-arm64
        sha=657610f36a2c0b04148a651f2f1308f58ef304e11f2991a4b7e0ad2207db1bce ;;
    Darwin-arm64)
        platform=macos-arm64
        sha=67037f4b13d6e8eacfd9f320dac2a02f9f6fe393263bed06d02ba281db2d9ee1 ;;
    *) echo "Unsupported compiler host" >&2; exit 1 ;;
esac
mkdir -p "$1"
cd "$1"
curl -fsSL --retry 3 "https://github.com/anomalyco/blood/releases/download/v$version/blood-$version-$platform.tar.gz" -o blood.tar.gz
if command -v sha256sum >/dev/null; then
    echo "$sha  blood.tar.gz" | sha256sum -c -
else
    echo "$sha  blood.tar.gz" | shasum -a 256 -c -
fi
tar -xzf blood.tar.gz
./blood -V
