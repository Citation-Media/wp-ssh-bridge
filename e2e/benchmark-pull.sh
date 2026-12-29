#!/usr/bin/env bash
# Run only against the disposable Docker fixtures. Reset both endpoints.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
mode="export"
if [ "${1:-}" = --full ]; then
    mode=full
    shift
fi
if [ "$#" != 2 ] && [ "$#" != 3 ]; then
    echo "usage: e2e/benchmark-pull.sh [--full] BASE_LINUX_BINARY CANDIDATE_LINUX_BINARY [PREVIOUS_LINUX_BINARY]" >&2
    exit 2
fi
mount="$here"/.state/bin/linux
[ -d "$mount" ] || { echo "Run e2e/wpsb-e2e up first" >&2; exit 1; }
scratch=$(mktemp -d "$mount/benchmark.XXXXXXXX")
trap 'rm -rf "$scratch"' EXIT
chmod 755 "$scratch"
install -m 755 "$1" "$scratch/base"
install -m 755 "$2" "$scratch/candidate"
if [ "$#" = 3 ]; then install -m 755 "$3" "$scratch/previous"; fi
"$here"/wpsb-e2e seed source workstation >&2
# The workstation shell expands the script with its own arguments.
# shellcheck disable=SC2016
"$here"/wpsb-e2e exec workstation bash -euc '
    cd /work
    TIMEFORMAT="%3R"
    export LC_ALL=C
    args=(pull --silent)
    if [[ "$2" = export ]]; then
        args+=(--skip-files --skip-import)
    else
        args+=(--clone-images)
    fi
    echo "sample executable seconds"
    if [[ -x "$1/previous" ]]; then
        # After the warmup each executable runs twice in each position.
        orders=("base previous candidate"
                "base previous candidate" "candidate previous base"
                "previous candidate base" "base candidate previous"
                "candidate base previous" "previous base candidate")
    else
        orders=("base candidate" "candidate base" "base candidate"
                "candidate base" "base candidate" "candidate base" "base candidate")
    fi
    for pair in "${!orders[@]}"; do
        order=${orders[pair]}
        for name in $order; do
            printf "%s %s " "$pair" "$name"
            { time "$1/$name" "${args[@]}" >/dev/null 2>&1; } 2>&1
            if [[ "$2" = full ]]; then
                test ! -e .wp-ssh/.downloads/db.sql.gz
                test -f public/wp-content/uploads/2026/09/wpsb-e2e.txt
                for option in wp_ssh_bridge_pseudonymized wpsb_e2e_elementor_flushed wpsb_e2e_acss_regenerated; do
                    wp --path=/work/public --skip-plugins --skip-themes option get "$option" >/dev/null
                done
            else
                gzip -t .wp-ssh/.downloads/db.sql.gz
            fi
        done
    done
' benchmark "/opt/wpsb-e2e/bin/${scratch##*/}" "$mode"
