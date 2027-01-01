#!/usr/bin/env bash
# Install the pinned compiler into an isolated CI or container directory.
set -euo pipefail
version=0.0.30
grep -Fq "toolchain: \"$version\"" blood/package.blood
case "$(uname -s)-$(uname -m)" in
    Linux-x86_64)
        platform=linux-x86_64
        sha=634709a5df3dcea0b6922ad6d48c426cfe92987f1457c4a13e678ab4915cf1ab ;;
    Linux-aarch64)
        platform=linux-arm64
        sha=db755c912a1de54152ba1cb7bebcc0cf7266356416df4f29e650df3bae96a387 ;;
    Darwin-arm64)
        platform=macos-arm64
        sha=302e8fa1c7cdf15822870f8c4577eb7fd1f4796f06beedba6f545f2ac55007ed ;;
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
