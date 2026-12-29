#!/usr/bin/env python3
"""Compare compiled Go benchmark binaries using the Go and Blood filter implementations."""

import argparse
import os
from pathlib import Path
import tempfile
import statistics
import subprocess


def sample(executable, workload, iterations, procs):
    # Go's benchmem cannot see native Blood allocations. Measure CPU and
    # peak resident memory for the whole child with wait4 instead.
    with tempfile.TemporaryFile(mode="w+t") as output:
        with subprocess.Popen(
            [executable, "-test.run=^$", f"-test.bench=^BenchmarkFilter$/^{workload}$",
             f"-test.benchtime={iterations}x"],
            stdout=output, env={**os.environ, "GOMAXPROCS": str(procs)},
        ) as process:
            _, status, usage = os.wait4(process.pid, 0)
            process.returncode = os.waitstatus_to_exitcode(status)
            if process.returncode:
                raise SystemExit(f"Benchmark {workload} failed in {executable}")
        output.seek(0)
        rows = [line.split() for line in output if line.startswith(f"BenchmarkFilter/{workload}")]
    if len(rows) != 1:
        raise SystemExit(f"Expected one benchmark for {workload} from {executable}")
    row = rows[0]
    elapsed = float(row[row.index("ns/op") - 1]) / 1e6
    cpu_ms = 1000 * (usage.ru_utime + usage.ru_stime) / iterations
    peak_mib = usage.ru_maxrss / (1024 ** 2 if os.uname().sysname == "Darwin" else 1024)
    return elapsed, cpu_ms, peak_mib


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--previous", type=Path, help="include a third build in the benchmark")
    parser.add_argument("--rounds", type=int, default=3, help="pairs of reversed runs per workload")
    parser.add_argument("--iterations", type=int, default=32, help="operations per process")
    parser.add_argument("--procs", type=int, default=1, help="Go execution slots, pair with taskset")
    workloads = ("Shop", "Plugin", "ShopGzip")
    parser.add_argument("--workload", choices=(*workloads, "PluginUnique"), help="run a single workload, including the optional distinct-value fixture")
    args = parser.parse_args()
    if min(args.rounds, args.iterations, args.procs) < 1:
        parser.error("rounds, iterations and procs must be positive")
    binaries = [args.baseline.resolve(), args.candidate.resolve()]
    names = ["baseline", "candidate"]
    orders = [(0, 1)]
    if args.previous:
        binaries.insert(1, args.previous.resolve())
        names.insert(1, "previous")
        # In three rounds each build runs twice in each position.
        orders = [(0, 1, 2), (1, 2, 0), (2, 0, 1)]
    print("workload      build         median ms/op  CPU ms/op        peak MiB")
    for workload in ([args.workload] if args.workload else workloads):
        timings = [[] for _ in binaries]
        for n in range(args.rounds):
            order = orders[n % len(orders)]
            for i in (*order, *reversed(order)):
                timings[i].append(sample(binaries[i], workload, args.iterations, args.procs))
        for build, rows in zip(names, timings):
            ms, cpu, peak = map(statistics.median, zip(*rows))
            print(f"{workload:<13} {build:<12} {ms:13.3f} {cpu:10.3f} {peak:12.1f}", flush=True)


if __name__ == "__main__":
    main()
