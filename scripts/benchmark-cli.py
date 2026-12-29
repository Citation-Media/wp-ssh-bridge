#!/usr/bin/env python3
"""Measure warm-cache CLI process latency in disposable standalone projects.

Usage: python3 scripts/benchmark-cli.py BASE CANDIDATE [--runs 50]
Run compare-cli.py separately for the full differential test suite.
"""

import argparse
import os
from pathlib import Path
import statistics
import subprocess
import tempfile
import time

CASES = {
    "help": ["help"],
    "version": ["version", "--short"],
    "provider": ["provider", "generate", "--kind", "all"],
    "domains": ["domains", "list", "--integration", "standalone"],
    "pull-setup": ["pull", "--silent", "--skip-db", "--skip-files", "--integration", "standalone"],
    "push-setup": ["push", "--silent", "--skip-db", "--skip-files", "--integration", "standalone"],
}
CONFIG = """pull_destination: source.test
pull_remote_path: /site
push_destination: target.test
push_remote_path: /site
pull_domain_replacements:
  - old: https://source.test
    new: https://workstation.test
"""


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--runs", type=int, default=50)
    args = parser.parse_args()
    if args.runs < 1:
        parser.error("--runs must be positive")
    binaries = [args.baseline.resolve(), args.candidate.resolve()]
    print("executable bytes", *(b.stat().st_size for b in binaries))
    print("workload         base ms   candidate ms   change")
    with tempfile.TemporaryDirectory(prefix="wpsb-bench-") as tmp:
        root = Path(tmp)
        (root / ".wp-ssh.yaml").write_text(CONFIG, encoding="utf-8")
        env = dict(HOME=tmp, PATH=tmp, TMPDIR=tmp, LC_ALL="C")
        for name, command in CASES.items():
            timings = [[], []]
            expected = None
            # Warm each executable, then reverse the order on alternate pairs.
            for pair in range(args.runs + 1):
                for i in (0, 1) if pair % 2 == 0 else (1, 0):
                    argv = [os.fspath(binaries[i]), *command]
                    start = time.perf_counter_ns()
                    result = subprocess.run(argv, cwd=root, env=env, stdin=subprocess.DEVNULL,
                                            capture_output=True, timeout=10, check=True)
                    elapsed = (time.perf_counter_ns() - start) / 1e6
                    output = (result.stdout, result.stderr)
                    if expected is not None and output != expected:
                        raise SystemExit(f"output mismatch in {name}")
                    expected = output
                    if pair:
                        timings[i].append(elapsed)
            base, candidate = map(statistics.median, timings)
            print(f"{name:<15} {base:8.3f} {candidate:14.3f} {candidate / base - 1:+8.1%}")


if __name__ == "__main__":
    main()
