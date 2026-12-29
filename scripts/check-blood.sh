#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export BLOOD_CPU=generic
python3 scripts/generate-blood-assets.py --check
(cd blood && blood check --frozen && blood lint && blood test --release)
scripts/build-blood.sh --static
python3 scripts/compare-cli.py dist/wp-ssh-bridge
python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge
