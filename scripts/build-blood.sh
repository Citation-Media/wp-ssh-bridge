#!/usr/bin/env bash
# Build a standalone executable with Blood, Clang, zlib and libdeflate.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p dist
export BLOOD_CPU=${BLOOD_CPU:-generic}
if [[ $(uname -s) == Darwin && -z "${BLOOD_CC:-}" ]] && command -v brew >/dev/null; then
    prefix=$(brew --prefix libdeflate)
    export CPATH="$prefix/include${CPATH:+:$CPATH}"
    export LIBRARY_PATH="$prefix/lib${LIBRARY_PATH:+:$LIBRARY_PATH}"
fi
if [[ -z "${BLOOD_CC:-}" ]] && ! command -v clang >/dev/null; then
    for compiler in clang-21 clang-20 clang-19 clang-18; do
        if command -v "$compiler" >/dev/null; then
            export BLOOD_CC="$compiler"
            break
        fi
    done
fi

if [[ "${1:-}" == --static ]]; then
    shift
    [[ $(uname -s) == Linux ]] || { echo '--static requires a Linux host' >&2; exit 1; }
    # Link against the host's static libc so the same executable works in
    # the Debian fixtures even on a host with a more recent glibc.
    temp=$(mktemp -d "${TMPDIR:-/tmp}/wpsb-cc.XXXXXXXX")
    trap 'rm -rf "$temp"' EXIT
    export WPSB_CLANG="${BLOOD_CC:-clang}"
    cat >"$temp/clang" <<'DRIVER'
#!/bin/sh
exec "$WPSB_CLANG" -static "$@"
DRIVER
    chmod +x "$temp/clang"
    export BLOOD_CC="$temp/clang"
fi

if [[ $# == 0 ]]; then set -- --release; fi
cd blood
blood build -o ../dist/wp-ssh-bridge "$@"
cp licenses/libdeflate.txt ../dist/libdeflate.txt
