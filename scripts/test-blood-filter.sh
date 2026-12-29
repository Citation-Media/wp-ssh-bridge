#!/usr/bin/env bash
# Run the same filter tests or benchmarks with the native Blood filter linked in.
# Example: scripts/test-blood-filter.sh -race -run '^TestFilter'
# Example: scripts/test-blood-filter.sh -run '^$' -bench '^BenchmarkFilter$' -benchmem
set -euo pipefail

cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/wpsb-filter.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT

# Only compile the SQL filter. These test callbacks never enter a release.
cp blood/{adapter*,config,credential,filter*,identity,layout,names,privacy,rules,scan*,statement*,stream,structured*,target}.blood "$tmp/"
cp scripts/filter-test.blood "$tmp/"
{
    echo 'Package { name: "bridge"'
    grep -E '^[[:space:]]*toolchain:' blood/package.blood
    echo '    ffi: Ffi { symbols: ["wpsb_*"] } }'
} > "$tmp/package.blood"
(cd "$tmp" && blood build bridge --release --emit staticlib -o libfilter.a)

CGO_ENABLED=1 go test -tags bloodfilter -ldflags "-extldflags '$tmp/libfilter.a -lm -pthread'" ./internal/app "$@"
