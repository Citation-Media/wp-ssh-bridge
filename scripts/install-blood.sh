#!/usr/bin/env bash
# Install the pinned compiler into an isolated CI or container directory.
set -euo pipefail
version=0.0.26
grep -Fq "toolchain: \"$version\"" blood/package.blood
case "$(uname -s)-$(uname -m)" in
    Linux-x86_64)
        platform=linux-x86_64
        sha=48d8559540831112ae35d5699db990eec5176566eee8e3ac29505fd34e62c1e6 ;;
    Linux-aarch64)
        platform=linux-arm64
        sha=5dfb7513c951b806aa32caf6c2bfedefd07e509571634624f5f27062ad219870 ;;
    Darwin-arm64)
        platform=macos-arm64
        sha=d057a989731a975d68da322a5cee546b72dff5a0553ae9a7df0bf3cdbe2bf028 ;;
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
