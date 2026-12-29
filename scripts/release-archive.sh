#!/usr/bin/env bash
# Build on Linux of the matching architecture or on an Apple Silicon Mac.
set -euo pipefail
cd "$(dirname "$0")/.."
os=$1
arch=$2
case "$VERSION" in ''|*[!0-9a-zA-Z.+_-]*) echo "Invalid version" >&2; exit 1 ;; esac
# Keep a release stamp out of subsequent development builds, even on failure.
original=$(mktemp)
cp blood/assets.blood "$original"
trap 'cp "$original" blood/assets.blood && rm -f "$original"' EXIT
python3 scripts/generate-blood-assets.py --version "$VERSION" --commit "$GITHUB_SHA" --date "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
case "$os/$arch" in
    linux/amd64|linux/arm64)
        scripts/build-blood.sh --static
        strip dist/wp-ssh-bridge
        ;;
    darwin/arm64|darwin/amd64)
        # macOS supplies zlib. Link libdeflate statically for both architectures.
        # Blood honors this override on the named macOS targets.
        export MACOSX_DEPLOYMENT_TARGET=14.4
        cpu=arm64
        target=macos-arm64
        if [ "$arch" = amd64 ]; then cpu=x86_64; target=macos-x64; fi
        prefix="$RUNNER_TEMP/deflate"
        mkdir -p "$prefix"
        curl -fsSL --retry 3 https://codeload.github.com/ebiggers/libdeflate/tar.gz/refs/tags/v1.23 -o "$prefix/source.tar.gz"
        echo "1ab18349b9fb0ce8a0ca4116bded725be7dcbfa709e19f6f983d99df1fb8b25f  $prefix/source.tar.gz" | shasum -a 256 -c -
        tar -xzf "$prefix/source.tar.gz" -C "$prefix"
        cmake -S "$prefix/libdeflate-1.23" -B "$prefix/build" -DCMAKE_BUILD_TYPE=Release \
            -DCMAKE_OSX_ARCHITECTURES="$cpu" -DLIBDEFLATE_BUILD_SHARED_LIB=OFF -DLIBDEFLATE_BUILD_GZIP=OFF
        cmake --build "$prefix/build" --target libdeflate_static --parallel
        cat > "$prefix/cc" <<'DRIVER'
#!/bin/sh
dir=$(dirname "$0")
exec clang -D_DARWIN_C_SOURCE -I"$dir/libdeflate-1.23" -L"$dir/build" "$@"
DRIVER
        chmod +x "$prefix/cc"
        BLOOD_CC="$prefix/cc" scripts/build-blood.sh --release --target "$target"
        lipo -verify_arch "$cpu" dist/wp-ssh-bridge
        otool -l dist/wp-ssh-bridge | awk -v min="$MACOSX_DEPLOYMENT_TARGET" '$1 == "minos" && $2 == min { ok=1 } END { exit !ok }'
        if otool -L dist/wp-ssh-bridge | grep -q 'libdeflate'; then exit 1; fi
        codesign --force --sign - dist/wp-ssh-bridge
        ;;
    *) exit 1 ;;
esac
if [ "$os/$arch" != darwin/amd64 ]; then
    test "$(dist/wp-ssh-bridge version --short)" = "$VERSION"
fi
mkdir -p dist/licenses
cp blood/licenses/*.txt dist/licenses/
for file in LICENSE THIRD-PARTY-NOTICES.md UNICODE-LICENSE.txt; do
    cp "$(dirname "$(command -v blood)")/$file" "dist/licenses/blood-$file"
done
tar -C dist -czf "dist/wp-ssh-bridge_${VERSION}_${os}_${arch}.tar.gz" wp-ssh-bridge licenses
