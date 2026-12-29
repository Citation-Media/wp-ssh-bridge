# Blood CLI measurements

## Blood 0.0.26 and the updated CLI

The baseline is Go at `3cc4820c2fe25c51e2fe1953987b2a0273da734b`. The two Blood builds target generic Linux amd64 with Clang 21, static zlib and libdeflate. The 0.0.26 build also changes the application. It uses the new UTF-8 conversion routines for borrowed and owned input, clones optional column sets, escapes terminal controls in diagnostics and tightens config handling. The measurements compare whole builds and cannot isolate a compiler effect.

### Full WordPress pull over SSH

One Docker project ran on CPUs 4–7 of a shared host. After one warmup per executable, six rounds covered every order. Each pull used `--silent --clone-images` and included database export, pseudonymization, import, file sync and builder regeneration. Outside the timer the harness checked dump removal, a synced upload, the pseudonymization marker and both builder markers.

| Build | Seconds in round order | Median seconds |
| --- | --- | ---: |
| Original Go | 7.088, 8.185, 8.253, 7.515, 7.271, 7.385 | 7.4500 |
| Blood 0.0.25 | 4.492, 4.741, 5.577, 5.348, 5.342, 4.975 | 5.1585 |
| Blood 0.0.26 | 4.348, 4.974, 7.609, 5.194, 4.816, 4.986 | 4.9800 |

The new build used 33.2% less time than original Go and finished ahead in all six rounds. Its median was 3.5% below 0.0.25, with three wins each. The 7.609 s run and the split result make a consistent speedup over 0.0.25 uncertain.

### Synthetic exports

These tests ran on CPUs 0–3 with a local SSH stub. The harness verifies each archive. The first run used six samples per build. A repeat used twelve while Docker tests were active on both CPU sets. The table shows medians in milliseconds and peak resident memory in MiB, always in Go, 0.0.25, 0.0.26 order.

| Fixture | Samples | Go ms | 0.0.25 ms | 0.0.26 ms | Peak MiB |
| --- | ---: | ---: | ---: | ---: | --- |
| Shop | 6 | 436 | 350 | 397 | 64.9 / 20.0 / 20.0 |
| Shop | 12 | 499 | 394 | 371 | 65.4 / 20.1 / 20.1 |
| Plugin | 6 | 601 | 431 | 419 | 63.8 / 20.5 / 20.5 |
| Plugin | 12 | 562 | 415 | 432 | 68.4 / 20.2 / 20.2 |

The order of the Blood versions changed between runs for both fixtures. Peak memory stayed around 20 MiB in both Blood builds. These are local fixtures, so network latency and import speed on a production site may dominate.

### Verification and reproduction

The stripped 0.0.26 executable is 5,905,416 bytes with SHA-256 `71092b144be1d97922334023b163cccbe8f2ca3913cd1a5f0994c0346e3e8cae`. All 167 Blood tests passed. The updated Go and Blood builds matched in 212 offline CLI cases. Against each of the original Go and Blood 0.0.25 builds, 206 of the previous 207 cases matched. The remaining case rejects `init --local-admin` as a pull-only option before validating its value. This prevents saving a private password through the flag.

A second build from a clean compiler cache produced identical bytes. The release executable passed all 28 container scenarios (353 assertions) using real SSH, WordPress and MariaDB. A separate Go stack passed 15 selected scenarios (262 assertions), including all pseudonymization cases. DDEV and wp-env were last exercised with the earlier build described below. Both filter implementations passed the shared Go race tests. The native large scan passed ThreadSanitizer. All ten compression chunk permutations passed in threaded and synchronous modes under ThreadSanitizer and AddressSanitizer with UndefinedBehaviorSanitizer.

Save the previous stripped executable before rebuilding. See the [build guide](README.md) for toolchain, reference build and Docker setup. For the repeat, append `--cycles 2` to each synthetic benchmark.

```bash
e2e/benchmark-pull.sh --full dist/wp-ssh-bridge-go dist/wp-ssh-bridge dist/wp-ssh-bridge-v025
taskset -c 0-3 python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge \
  --benchmark-against dist/wp-ssh-bridge-go --previous dist/wp-ssh-bridge-v025
taskset -c 0-3 python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge \
  --benchmark-against dist/wp-ssh-bridge-go --previous dist/wp-ssh-bridge-v025 --plugin
```

## Blood 0.0.25 on the same application source

The reference is the original Go checkout at `3cc4820c2fe25c51e2fe1953987b2a0273da734b`. Blood 0.0.24 is the build with optimized local WP-CLI calls. The 0.0.25 build used a fresh compiler cache, the same source, the generic CPU target, Clang 21 and the same static libraries. All four Blood package content hashes stayed the same when the lockfile moved to the new tag. Both Blood executables are stripped, static Linux amd64 builds of 5,864,456 bytes. The new SHA-256 is `ad7500745ca6a84bb71b604ae629af749b11e3e9a4f58990ce201a0944eda9b1`.

### WordPress over SSH

The same Docker project ran all three executables with CPU affinity 4–7 on the shared EPYC 9645 host. Each mode started with a fresh source and workstation. After one warmup, six rounds covered every order. The full pull includes file sync with `--clone-images`, pseudonymization, import and CSS regeneration. The export skips files and import. Checks outside the timing interval verified dump removal, a synced file, the pseudonymization marker and two builder markers after each full pull, and gzip integrity after each export.

| Mode | Build | Seconds in round order | Median seconds |
| --- | --- | --- | ---: |
| Full pull | Go | 8.804, 8.626, 8.886, 8.890, 9.514, 8.530 | 8.8450 |
| Full pull | Blood 0.0.24 | 5.354, 5.309, 6.294, 6.516, 6.009, 5.889 | 5.9490 |
| Full pull | Blood 0.0.25 | 5.428, 5.617, 5.830, 6.289, 6.350, 5.192 | 5.7235 |
| Export | Go | 2.583, 2.557, 2.202, 2.314, 2.455, 2.383 | 2.4190 |
| Export | Blood 0.0.24 | 1.713, 1.836, 1.778, 1.702, 1.932, 1.954 | 1.8070 |
| Export | Blood 0.0.25 | 1.987, 2.260, 1.757, 1.900, 1.851, 1.732 | 1.8755 |

Compared with 0.0.24, the median full pull took 3.8% less time and the median export took 3.8% more. Each Blood version won three of the six rounds in each mode. The measurements do not establish a consistent speedup from the compiler change. Blood 0.0.25 finished ahead of Go in all six rounds in both modes, with median times down 35.3% for full pulls and 22.5% for exports.

### Synthetic exports and filters

The local SSH stub and microbenchmarks ran on CPUs 0–3, or CPU 2 alone, during the Docker measurements. Compare builds within each row. Host load, CPU affinity and scheduling differ from earlier sessions. The tables show six-sample medians. Each export used the complete executable and verified the resulting archive. Each filter sample ran 32 operations in a Go harness. ShopGzip uses Go compression for all filters.

| Complete export | CPUs | Go ms | 0.0.24 ms | 0.0.25 ms | Peak MiB in the same order |
| --- | ---: | ---: | ---: | ---: | ---: |
| Plugin | 4 | 572 | 597 | 611 | 58.7 / 20.3 / 20.3 |
| Shop, 4,096 guests | 4 | 545 | 331 | 375 | 64.2 / 20.0 / 20.0 |
| Shop, 131,072 guests | 4 | 473 | 432 | 394 | 66.1 / 19.9 / 19.9 |
| Shop, 4,096 guests | 1 | 843 | 582 | 517 | 52.5 / 19.9 / 19.9 |

| Filter | CPUs | Go ms/op | 0.0.24 ms/op | 0.0.25 ms/op |
| --- | ---: | ---: | ---: | ---: |
| PluginUnique | 4 | 31.693 | 18.212 | 17.469 |
| Shop | 4 | 25.173 | 18.971 | 17.185 |
| Plugin | 4 | 57.660 | 16.014 | 14.128 |
| ShopGzip | 4 | 44.603 | 35.486 | 34.077 |
| PluginUnique | 1 | 81.879 | 32.928 | 39.170 |

The plugin export was slower than Go on CPUs 0–3. To check sensitivity to scheduling, a second run used CPUs 4–7 after the SSH benchmarks, with two cycles and twelve measured samples per build. Median elapsed times were 623 ms for Go, 452 ms for 0.0.24 and 409 ms for 0.0.25. Peak RSS was 68.3, 20.5 and 20.5 MiB respectively. The ordering changed, so neither run alone supports a general performance claim for this fixture.

Startup with warm caches was mixed across 101 runs per command. Median help time went from 1.479 to 1.529 ms, version from 1.777 to 1.660 ms, provider from 2.695 to 2.097 ms, domains from 2.046 to 2.418 ms, pull setup from 3.033 to 3.064 ms and push setup from 2.975 to 2.995 ms.

### Verification and reproduction

Blood 0.0.25 passed all 164 release tests, type checking and lint. The Go suite and generated asset checks passed. The new binary matched both reference binaries on all 207 offline cases. Runtime tests for compressed streams, interruptions, SSH cleanup and fallback behaviour also passed. The live checks for this update cover the two SSH benchmarks. The separate DDEV and wp-env projects were not rerun.

To reproduce, save the prior optimized executable as `dist/wp-ssh-bridge-v024` before rebuilding. Use the original Go reference described below. The two benchmark commands reset the source and workstation of the disposable Docker stack. Run them after bringing that stack up.

```bash
(cd blood && blood -V && blood test --release && blood check && blood lint)
scripts/build-blood.sh --static
strip dist/wp-ssh-bridge
e2e/benchmark-pull.sh --full dist/wp-ssh-bridge-go dist/wp-ssh-bridge dist/wp-ssh-bridge-v024
e2e/benchmark-pull.sh dist/wp-ssh-bridge-go dist/wp-ssh-bridge dist/wp-ssh-bridge-v024
taskset -c 0-3 python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge \
  --benchmark-against dist/wp-ssh-bridge-go --previous dist/wp-ssh-bridge-v024 --plugin
```

## Earlier full pull after optimizing local WP-CLI calls

On Linux amd64, the optimized Blood 0.0.24 build took **25.8% less time than the preceding Blood 0.0.24 build and 28.7% less than the original Go reference**. It finished first in all six measured rounds. Even its slowest run was faster than the fastest run of either reference in this sample.

| Build | Seconds in round order | Median seconds |
| --- | --- | ---: |
| Go | 6.911, 7.115, 6.523, 6.687, 6.552, 6.124 | 6.6195 |
| Blood before | 6.030, 7.619, 6.168, 6.990, 6.555, 6.025 | 6.3615 |
| Blood optimized | 4.650, 5.408, 4.293, 4.787, 4.062, 4.873 | 4.7185 |

The stripped static executable is 5,864,456 bytes, SHA-256 `f836f79b011677e8010c8dde9d8d2fff5a08f2ccf6f19d87ba1af3604f01c1ee`. The two reference hashes are in the next section. The fixture used real SSH, WordPress, WP-CLI 2.12 and MariaDB on four CPUs (4–7). A second Docker project ran functional tests on CPUs 0–3. One warmup round preceded all six permutations of the three programs. Each run performed a repeated `pull --silent --clone-images` against the same seeded site with file sync, pseudonymization, import and maintenance enabled. Outside the timer, the script verified file transfer, dump cleanup, the pseudonymization marker and both CSS rebuild markers.

In this fixture the multisite check and seven builder attempts previously required nine local WP-CLI starts. The new path used three, one to discover available commands and two to execute them. The plugin inventory also avoids an unnecessary update check. Actual gains depend on PHP startup cost, installed builders, network latency and transfer volume. The fixture has two builder stand-ins. A custom extension that registers only for a particular command and loads from a nonstandard path may evade discovery. Unavailable or malformed discovery results trigger the previous individual calls.

To repeat after starting the disposable stack, retain the previous executable before rebuilding and run the following command. This resets the source and workstation.

```bash
e2e/benchmark-pull.sh --full dist/wp-ssh-bridge-go dist/wp-ssh-bridge dist/wp-ssh-bridge-before-pull
```

All 164 Blood release tests, check, lint, Go tests and runtime checks passed. Each of the two reference binaries matched the optimized CLI in 207 offline cases. Six Docker scenarios passed 70 assertions across page builders, standalone pull, multisite placeholders, legacy SSH, push to a new host and cloning an existing site. A separate pull rejected both the new plugin flag and the command discovery call and verified that the two CSS rebuilds still ran. DDEV argument routing was tested with stubs. The optional live DDEV and wp-env projects were not rerun.

## Blood 0.0.24 before optimizing local WP-CLI calls

The original Go reference is commit `3cc4820c2fe25c51e2fe1953987b2a0273da734b`. Blood 0.0.23 is the previous libdeflate build. The new build combines the compiler update with changes to SQL quoting, identity lookups, structured data and concurrent scanning. These numbers measure their combined effect. All three builds ran on the same shared Linux amd64 AMD EPYC 9645 host, using Go 1.26.8 and Clang 21. The stripped Blood builds link statically, and Go uses its default linker settings.

| Executable | Bytes | SHA-256 |
| --- | ---: | --- |
| Go | 10,465,545 | `2cfac3c7965d242f8d1349dec02a765f9ef003f790cac37394e4f541cd4d5bd5` |
| Blood 0.0.23 | 6,175,672 | `1604cedbdc9237cbcf0340ad3f0ae6f024f752b5e56cbed757af2fdcf5f0b75f` |
| Blood 0.0.24 | 5,860,360 | `bba4cc3b2791e5e33d350826fcf7eef88a9639b1db45909aaa30e742fbf34610` |

### Compressed exports through the complete CLI

Each executable ran `provider db-pull` against a local SSH stub. One warmup preceded six measured runs per build in all six orders. Times and peak RSS are medians. CPU time and RSS come from `wait4`. The plugin fixture has 131,072 distinct rows of text, nested PHP serialization and escaped JSON. The shop fixture has 131,072 orders plus 131,072 addresses. After each run the harness reads the complete gzip archive, checks the marker, counts rows and checks for original values. It also checks plugin row order. Four-CPU tests used cores 4–7, single-CPU tests used core 6. Concurrent Docker scenarios were restricted to cores 0–3.

| CPUs | Fixture | Build | Elapsed ms | CPU ms | Peak MiB | Gzip bytes |
| ---: | --- | --- | ---: | ---: | ---: | ---: |
| 4 | Plugin | Go | 474 | 1,324 | 59.6 | 4,337,932 |
| 4 | Plugin | 0.0.23 | 704 | 793 | 20.0 | 4,305,109 |
| 4 | Plugin | 0.0.24 | 327 | 661 | 20.0 | 4,305,250 |
| 4 | Shop, 4,096 guests | Go | 371 | 759 | 64.5 | 5,892,543 |
| 4 | Shop, 4,096 guests | 0.0.23 | 334 | 394 | 19.9 | 5,778,674 |
| 4 | Shop, 4,096 guests | 0.0.24 | 337 | 377 | 19.9 | 5,778,922 |
| 4 | Shop, 131,072 guests | Go | 527 | 835 | 65.5 | 5,893,072 |
| 4 | Shop, 131,072 guests | 0.0.23 | 417 | 443 | 20.0 | 5,779,011 |
| 4 | Shop, 131,072 guests | 0.0.24 | 374 | 398 | 20.0 | 5,779,378 |
| 1 | Shop, 4,096 guests | Go | 713 | 604 | 52.4 | 5,892,576 |
| 1 | Shop, 4,096 guests | 0.0.23 | 553 | 407 | 19.9 | 5,778,486 |
| 1 | Shop, 4,096 guests | 0.0.24 | 497 | 356 | 19.9 | 5,777,804 |

The plugin export took 53.6% less time than 0.0.23 and 31.0% less than Go. In the four-CPU shop run with repeated guests the new build took 3 ms longer than 0.0.23. Small differences on this shared host may reflect scheduling noise.

### Filter and startup

The same Go benchmark runs each filter for 32 operations per sample, six samples per build. Each cell gives the median elapsed milliseconds per operation, CPU milliseconds per operation and peak MiB for the process. The two Blood columns use a Go test adapter. ShopGzip runs Go pgzip around both filters. Its peak RSS remains higher for the adapter and elapsed time was within 1% of Go. The standalone programs above have their own compression pipelines.

| CPUs | Fixture | Go | Blood 0.0.23 | Blood 0.0.24 |
| ---: | --- | ---: | ---: | ---: |
| 4 | PluginUnique | 22.372 / 73.304 / 36.2 | 42.681 / 43.717 / 26.0 | 11.750 / 32.569 / 27.6 |
| 4 | Plugin | 22.957 / 75.851 / 34.0 | 15.525 / 16.605 / 26.1 | 8.426 / 16.112 / 26.4 |
| 4 | Shop | 24.731 / 47.765 / 29.5 | 19.525 / 20.140 / 23.4 | 17.876 / 17.996 / 24.4 |
| 4 | ShopGzip | 23.306 / 47.543 / 61.4 | 22.968 / 27.435 / 87.4 | 23.419 / 28.528 / 85.8 |
| 1 | PluginUnique | 68.387 / 68.130 / 31.8 | 40.732 / 41.253 / 24.8 | 28.075 / 28.516 / 25.5 |

On four CPUs the 8,192-row PluginUnique scan took 47.5% less time than Go and 72.5% less time than 0.0.23. Across 101 warm-cache launches per command, median command startup ranged from 1.144 to 1.485 ms for Blood and 4.641 to 6.687 ms for Go. This covers help, version, provider generation, domains and pull/push setup.

### WordPress over SSH

The same stripped executable ran against WordPress, WP-CLI and MariaDB in a disposable Docker project on four CPUs. Each mode began with fresh sites and one warmup pair. The six measured pairs alternated the starting executable. Export skips files and import and checks the gzip archive. Full pull includes files and import and verifies a downloaded file, dump cleanup and the pseudonymization marker.

| Mode | Build | Seconds in pair order | Median seconds |
| --- | --- | --- | ---: |
| Export | Go | 1.968, 2.085, 1.954, 1.913, 1.931, 1.778 | 1.9425 |
| Export | Blood 0.0.24 | 1.672, 1.866, 1.767, 1.836, 1.737, 1.654 | 1.7520 |
| Full | Go | 6.537, 6.354, 6.068, 6.034, 6.831, 6.637 | 6.4455 |
| Full | Blood 0.0.24 | 6.421, 6.019, 6.335, 6.250, 6.621, 6.512 | 6.3780 |

Blood finished first in all six export pairs and four of six full pulls. Median elapsed time fell by 9.8% for export and 1.0% for full pull. Full-pull ranges overlap substantially, so this sample cannot establish a consistent end-to-end advantage.

## Earlier build with Blood 0.0.23

The reference is the original Go checkout at `3cc4820c2fe25c51e2fe1953987b2a0273da734b`. Previous Blood is the first concurrent zlib writer. Current Blood uses libdeflate 1.23 for filtered exports, stores consecutive order links in a vector and reuses a scanned SQL literal only for identical values in the same column of one INSERT without row-dependent rules. The two metadata queries can share a single WP-CLI process on the source.

Linux amd64, shared AMD EPYC 9645 host, Go 1.26.8, Blood 0.0.23 and Clang 21. The stripped Blood build links libc, zlib and libdeflate statically. Go uses its default linker settings. All comparisons use the original Go executable, including those after the user ID fix in the working tree.

| Executable | Bytes | SHA-256 |
| --- | ---: | --- |
| Go | 10,465,545 | `2cfac3c7965d242f8d1349dec02a765f9ef003f790cac37394e4f541cd4d5bd5` |
| Previous Blood | 6,085,528 | `9a572ae2dbe8b08329947292d0ce8b05ccbad3b6c310a5b16810852648b0063d` |
| Current Blood | 6,175,672 | `1604cedbdc9237cbcf0340ad3f0ae6f024f752b5e56cbed757af2fdcf5f0b75f` |

### Large compressed exports

Each executable ran `provider db-pull` against the same local SSH stub. One warmup preceded twelve timed runs per executable in two cycles of all six orders. The table shows medians. CPU time and peak resident memory come from `wait4` and include the stub. The Python launcher sets a floor on visible peak memory. The host was shared. Docker scenario containers were confined to CPUs 0–3 while the synthetic workloads used CPUs 4–7 or CPU 6.

Both fixtures have 131,072 orders and 131,072 addresses. The first uses 4,096 returning guests and 26,410,597 bytes of SQL. The second uses a different guest address on every order and 26,597,151 bytes of SQL. Outside the timed interval the harness reads every gzip member, counts both types of row, checks the push interlock and searches for planted data. Random per-export keys cause small changes in archive size.

| CPUs | Guests | Build | Elapsed ms | CPU ms | Peak MiB | Gzip bytes |
| ---: | ---: | --- | ---: | ---: | ---: | ---: |
| 4 | 4,096 | Go | 592 | 852 | 66.9 | 5,893,711 |
| 4 | 4,096 | Previous Blood | 531 | 632 | 19.9 | 6,831,022 |
| 4 | 4,096 | Current Blood | 449 | 463 | 19.9 | 5,779,148 |
| 4 | 131,072 | Go | 570 | 872 | 66.4 | 5,893,629 |
| 4 | 131,072 | Previous Blood | 648 | 702 | 19.7 | 6,831,246 |
| 4 | 131,072 | Current Blood | 489 | 519 | 19.7 | 5,779,218 |
| 1 | 4,096 | Go | 852 | 702 | 52.2 | 5,893,784 |
| 1 | 4,096 | Previous Blood | 880 | 645 | 20.1 | 6,831,779 |
| 1 | 4,096 | Current Blood | 608 | 450 | 20.1 | 5,779,868 |

For returning guests the four-CPU run took 24.2% less time than Go and 15.4% less than previous Blood. For distinct guests the reductions were 14.2% and 24.5%. On one CPU the reduction relative to Go was 28.6%. The current build produced archives about 1.9% smaller than Go and used about 70% less measured peak memory on four CPUs. Its executable grew 1.5% from the previous Blood build and is 41.0% smaller than Go.

### Command startup

Median milliseconds for 101 alternating pairs per command after warmup. Each pair checked both output streams and exit status. Setup commands skip transfers.

| Command | Go | Blood | Change |
| --- | ---: | ---: | ---: |
| help | 4.952 | 0.929 | -81.2% |
| version | 5.782 | 1.325 | -77.1% |
| provider | 5.574 | 1.198 | -78.5% |
| domains | 6.140 | 1.495 | -75.7% |
| pull-setup | 5.806 | 1.366 | -76.5% |
| push-setup | 5.977 | 1.521 | -74.6% |

### WordPress over SSH

Each mode starts from a freshly seeded source and workstation. After a warmup pair, six measured pairs alternate which executable goes first. Export uses `pull --silent --skip-files --skip-import` and verifies the archive with `gzip -t`. A full pull uses `pull --silent --clone-images` and includes file synchronization, import and post-pull processing. After timing, the script checks the synced file, dump cleanup and the imported push interlock. Files already exist after warmup. Small timing differences relative to the spread of these samples are inconclusive.

| Mode | Executable | Seconds in pair order | Median seconds |
| --- | --- | --- | ---: |
| Export | Go | 2.579, 2.304, 2.307, 2.327, 2.390, 2.378 | 2.3525 |
| Export | Current Blood | 2.077, 2.314, 2.214, 1.910, 2.171, 2.247 | 2.1925 |
| Full pull | Go | 7.159, 6.872, 6.409, 6.230, 7.076, 6.598 | 6.7350 |
| Full pull | Current Blood | 7.481, 6.430, 6.212, 6.490, 6.251, 6.219 | 6.3405 |

Blood finished first in five of six export pairs and four of six full pulls. Median times fell by 6.8% and 5.9% respectively. The ranges overlap for both workloads.

### Filter microbenchmarks

Both programs use the Go test harness. The candidate links only the Blood filter. Three rounds of Go, Blood, Blood, Go gave six samples per program with 32 operations per sample. Shop has 8,192 orders and addresses. Plugin has 8,192 rows with varying plain text and repeated PHP and JSON. PluginUnique varies all three fields while preserving the encoded lengths. ShopGzip runs Go compression for both filters, so its memory figure includes the test adapter and Go runtime. The large export benchmark above measures the actual CLI.

| CPUs | Workload | Build | Median ms/op | CPU ms/op | Peak MiB |
| ---: | --- | --- | ---: | ---: | ---: |
| 4 | Shop | Go | 22.129 | 40.435 | 31.0 |
| 4 | Shop | Blood | 16.369 | 16.934 | 25.1 |
| 4 | Plugin | Go | 39.414 | 76.966 | 39.8 |
| 4 | Plugin | Blood | 15.392 | 15.858 | 25.9 |
| 4 | ShopGzip | Go | 21.149 | 45.422 | 55.6 |
| 4 | ShopGzip | Blood | 20.695 | 24.948 | 86.0 |
| 4 | PluginUnique | Go | 38.993 | 75.084 | 44.6 |
| 4 | PluginUnique | Blood | 42.299 | 40.024 | 28.2 |
| 1 | Plugin | Go | 75.625 | 62.589 | 31.6 |
| 1 | Plugin | Blood | 18.697 | 14.008 | 26.1 |
| 1 | PluginUnique | Go | 103.053 | 64.712 | 31.9 |
| 1 | PluginUnique | Blood | 80.011 | 40.912 | 25.1 |

The four-CPU run with repeated plugin values took 61.0% less time. With every value different, Blood used 46.7% less CPU time but took 8.5% longer. On one CPU it finished both plugin workloads faster. The mixed Go compression harness peaked 54.7% higher with the Blood adapter. Its compression library and allocation behavior differ from the standalone executable. The two sets of figures should be interpreted separately.

## Historical results

<details>
<summary>Sequential Blood and first concurrent zlib build</summary>

On four CPUs the optimized Blood build reduced median time for the large shop export from **636 ms to 380 ms**. Go took 362 ms in the same run. Both Blood builds peaked at 19.8 MiB, compared with 65.1 MiB for Go. These are measurements of the local export pipeline. Real SSH pulls also include WordPress, MariaDB and file transfer time.

## Executables

Linux amd64, shared AMD EPYC 9645 host, Go 1.26.8, Blood 0.0.23 and Clang 21. The reference is the original checkout at `3cc4820c2fe25c51e2fe1953987b2a0273da734b`. All three stripped builds report `0.3.4 (local, unknown)`. Go uses the default host linker settings. Blood links libc and zlib statically and has no Go runtime. The [build guide](README.md) describes the dependencies and test environment.

| Executable | Bytes | SHA-256 |
| --- | ---: | --- |
| Go | 10,465,545 | `2cfac3c7965d242f8d1349dec02a765f9ef003f790cac37394e4f541cd4d5bd5` |
| Blood, sequential | 6,081,152 | `fd587a585ea11a5a02dbd9cf0980f1404343a8bd8766c62d2c65223217d6bdf5` |
| Blood, optimized | 6,085,528 | `9a572ae2dbe8b08329947292d0ce8b05ccbad3b6c310a5b16810852648b0063d` |

## Large export with concurrent compression

The three executables ran `provider db-pull` against a local SSH stub before starting the Docker tests. Each workload used one warmup and six timed rounds in all six possible orders. The table shows medians. CPU time and peak resident memory come from `wait4`. After each run the harness decompressed the archive and verified the row counts, pseudonymization marker and removal of the planted email addresses and first name.

Each export contains 131,072 orders and 131,072 addresses. The first fixture uses 4,096 returning guests and 26,410,597 bytes of SQL. A second fixture gives each order a different guest address and contains 26,597,151 bytes of SQL.

| CPUs | Guests | Build | Elapsed ms | CPU ms | Peak MiB | Gzip bytes |
| ---: | ---: | --- | ---: | ---: | ---: | ---: |
| 4 | 4,096 | Go | 362 | 789 | 65.1 | 5,892,296 |
| 4 | 4,096 | Blood, sequential | 636 | 564 | 19.8 | 6,831,210 |
| 4 | 4,096 | Blood, optimized | 380 | 532 | 19.8 | 6,831,043 |
| 4 | 131,072 | Go | 393 | 746 | 64.1 | 5,892,496 |
| 4 | 131,072 | Blood, sequential | 680 | 607 | 19.7 | 6,830,908 |
| 4 | 131,072 | Blood, optimized | 442 | 553 | 19.7 | 6,831,242 |
| 1 | 4,096 | Go | 683 | 609 | 52.1 | 5,893,261 |
| 1 | 4,096 | Blood, sequential | 683 | 635 | 19.6 | 6,830,736 |
| 1 | 4,096 | Blood, optimized | 651 | 567 | 19.6 | 6,832,693 |

On four CPUs the optimized executable took 40.3% less time for returning guests and 35.0% less for distinct guests. It still took 5.0% and 12.5% longer than Go respectively, and produced roughly 16% larger archives. On one CPU compression remained synchronous. The SQL parser skips two searches for ordinary quoted fields and writes replacements directly into reusable cell buffers.

The original 69% gap below came from an earlier run on a shared machine. Use the three-way measurements above for the effect of this change. A separate instrumented sequential build spent about 0.19 CPU seconds of 0.57 in gzip writes.

## Earlier measurements with the sequential build

The following SSH, startup and filter timings refer to the first Blood build listed above.

### Real WordPress pulls over SSH

The workstation pulled from a seeded MariaDB and WordPress source. Each mode started from a fresh seed. The first pair warmed the fixtures, then six measured pairs alternated the executable that ran first. All runs used `pull --silent`. Export adds `--skip-files --skip-import` and includes remote export, transfer, pseudonymization and compression. Full pulls add `--clone-images` to match the standalone pull scenario and include file synchronization, import and post-pull processing. These are repeated pulls, so the files already exist after warmup.

After each timed export the script verifies the gzip archive. After each full pull it checks that the archive was removed, the synced file exists and the imported database has the pseudonymization marker. Results are elapsed seconds in pair order. Shared-host load and the short sample series limit how precisely these measurements predict production performance.

| Mode | Executable | Seconds in pair order | Median seconds |
| --- | --- | --- | ---: |
| Export only | Go | 2.555, 2.426, 2.276, 2.381, 2.398, 2.629 | 2.4120 |
| Export only | Blood | 2.529, 2.140, 2.373, 2.500, 2.266, 2.397 | 2.3850 |
| Full pull | Go | 8.751, 8.592, 7.925, 7.796, 6.559, 9.892 | 8.2585 |
| Full pull | Blood | 7.678, 9.111, 8.181, 7.706, 7.311, 9.085 | 7.9435 |

Blood reduced median elapsed time by 1.1% for exports and 3.8% for full pulls. Both differences are small relative to the spread of these samples.

### Standalone compressed export

Each executable ran `provider db-pull` against the same offline SSH fixture. The input contains 26,410,597 bytes of SQL with 131,072 orders and 131,072 addresses across 4,096 guest email addresses. The executable runs its own decompressor, filter, identity registry, compressor and file writer. Validation decompresses each output, counts both types of row, checks for planted values and verifies the push interlock after timing.

Each cell reports the median of six measured pairs after warmup. CPU time and peak resident memory come from `wait4`. CPU time includes the stub processes. The compression ratio can vary because each export uses a fresh random key.

| CPUs | Go s | Blood s | Go CPU s | Blood CPU s | Go peak MiB | Blood peak MiB | Go gzip bytes | Blood gzip bytes |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 0.691 | 0.687 | 0.611 | 0.574 | 53.8 | 19.6 | 5,892,720 | 6,830,402 |
| 4 | 0.423 | 0.713 | 0.780 | 0.625 | 65.4 | 19.4 | 5,892,602 | 6,831,286 |

In this run the sequential Blood build used 70% less peak memory, took 69% longer and wrote a 16% larger gzip archive on four CPUs.

### CLI startup

Median milliseconds per new process on CPUs 4–7, with warm filesystem caches. After warmup, the benchmark reverses the order on alternating pairs, checks stdout and stderr, and requires a successful exit. Each command used 101 measured runs per executable. The two setup commands use a standalone project with a source and target and skip both database and file transfers.

| Command | Go | Blood | Change |
| --- | ---: | ---: | ---: |
| `help` | 7.888 | 1.967 | -75.1% |
| `version --short` | 7.855 | 1.769 | -77.5% |
| `provider generate --kind all` | 7.792 | 2.032 | -73.9% |
| `domains list` | 9.392 | 2.717 | -71.1% |
| Pull setup | 10.051 | 2.868 | -71.5% |
| Push setup | 7.745 | 2.195 | -71.7% |

This run followed the WordPress tests. A separate 101-pair run during Docker tests showed 67–76% lower startup times for Blood. The absolute times changed with host load.

### Streaming filter

The two test binaries use the same Go benchmark code. One uses the original Go filter and the other links the Blood filter through a test adapter. Shop contains 8,192 orders and 8,192 addresses. Plugin contains 8,192 custom rows with plain text, nested PHP serialization and JSON. ShopGzip runs Shop through the Go compression pipeline in both test programs. The standalone export benchmark above measures the actual CLI compression implementations.

Each workload ran three rounds in Go, Blood, Blood, Go order. Each cell reports the median of six processes per build with 32 operations per process. The Go benchmark timer measures elapsed time. CPU time includes process startup divided by 32. Peak resident memory covers the whole test process, including the test adapter and native allocations. CPU affinity and `GOMAXPROCS` were set to one or four CPUs.

| CPUs | Workload | Go ms/op | Blood ms/op | Go CPU ms/op | Blood CPU ms/op | Go peak MiB | Blood peak MiB |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | Shop | 26.236 | 19.055 | 23.734 | 18.795 | 27.2 | 23.3 |
| 1 | Plugin | 60.735 | 38.547 | 58.064 | 36.700 | 31.3 | 26.3 |
| 1 | ShopGzip | 39.205 | 34.714 | 33.959 | 30.623 | 52.3 | 59.3 |
| 4 | Shop | 20.821 | 19.384 | 34.407 | 19.882 | 31.2 | 25.5 |
| 4 | Plugin | 40.991 | 41.894 | 74.105 | 41.381 | 42.0 | 29.5 |
| 4 | ShopGzip | 34.718 | 34.350 | 44.067 | 35.143 | 63.7 | 97.3 |

On one CPU the Blood filter reduced elapsed time by 11–37%. On four CPUs the plugin benchmark took 2.2% longer, and peak memory in the compressed test harness rose by 53%. Go allocation counters omit native allocations, so the table uses process memory throughout.

</details>

## Reproduce

Run from the repository root with the toolchain in the [build guide](README.md). Choose CPUs available on your machine for `taskset`. The Go baseline in the first table uses the host’s default dynamic linking. The archive contains only the original Go code. The only addition to its test tree is the benchmark fixture.

```bash
ref=$(mktemp -d)
git archive 3cc4820c2fe25c51e2fe1953987b2a0273da734b -- go.mod go.sum internal cmd/wp-ssh-bridge | tar -xf - -C "$ref"
cp internal/app/pseudonymize_bench_test.go "$ref/internal/app/"
(
  cd "$ref"
  go build -trimpath -ldflags '-s -w' -o go-bridge ./cmd/wp-ssh-bridge
  go test -c -o go-filter.test ./internal/app
)
export BLOOD_CPU=generic
scripts/build-blood.sh --static
strip dist/wp-ssh-bridge
scripts/test-blood-filter.sh -c -o "$ref/blood-filter.test"
python3 scripts/compare-cli.py "$ref/go-bridge" dist/wp-ssh-bridge
taskset -c 4-7 python3 scripts/benchmark-cli.py "$ref/go-bridge" dist/wp-ssh-bridge --runs 101
taskset -c 6 python3 scripts/benchmark-filter.py "$ref/go-filter.test" "$ref/blood-filter.test"
taskset -c 4-7 python3 scripts/benchmark-filter.py "$ref/go-filter.test" "$ref/blood-filter.test" --procs 4
taskset -c 4-7 python3 scripts/benchmark-filter.py "$ref/go-filter.test" "$ref/blood-filter.test" --procs 4 --workload PluginUnique
taskset -c 6 python3 scripts/benchmark-filter.py "$ref/go-filter.test" "$ref/blood-filter.test" --workload PluginUnique
for cpus in 6 4-7; do
  taskset -c "$cpus" python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge --benchmark-against "$ref/go-bridge"
done
```

To include the previous build in the current tables, save its executable and filter test before rebuilding. Omit the `--previous` arguments for a two-way comparison. Add `--workload PluginUnique` for the distinct-value filter test or `--guests 131072` for the high-cardinality shop export.

```bash
taskset -c 4-7 python3 scripts/benchmark-filter.py "$ref/go-filter.test" "$ref/blood-filter.test" \
  --procs 4 --previous "$ref/previous-filter.test"
taskset -c 4-7 python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge \
  --benchmark-against "$ref/go-bridge" --previous dist/wp-ssh-bridge-v023 --plugin
```

For the earlier three-way comparison, save the previous executable as `dist/wp-ssh-bridge-previous` before rebuilding. Pass that path with `--previous`. Without it the script runs a two-way comparison.

```bash
for cpus in 4-7 6; do
  taskset -c "$cpus" python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge \
    --benchmark-against "$ref/go-bridge" --cycles 2 --previous dist/wp-ssh-bridge-previous
done
taskset -c 4-7 python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge \
  --benchmark-against "$ref/go-bridge" --cycles 2 --previous dist/wp-ssh-bridge-previous --guests 131072
```

With a disposable [end-to-end stack](../e2e/README.md) already running, each of these commands resets the source and workstation. Keep other tests off that stack while measuring.

```bash
e2e/benchmark-pull.sh "$ref/go-bridge" dist/wp-ssh-bridge
e2e/benchmark-pull.sh --full "$ref/go-bridge" dist/wp-ssh-bridge
```

## Earlier verification scope

The previous Blood 0.0.24 build passed 162 release tests, check and lint. The stripped Linux amd64 executable matched the original Go, updated Go and previous Blood executable in all 207 offline cases each. Three isolated WordPress, SSH and MariaDB stacks passed all 28 Docker scenarios with 353 assertions. The optional DDEV and wp-env runs below used 0.0.23.

The Go suite, vet, Go filter race tests, Go suite for the application linked to the Blood filter with the race detector, and asset checks passed. The native parallel scan test passed with Blood ThreadSanitizer. The C compression tests passed all ten permutations in synchronous and threaded modes under ThreadSanitizer and AddressSanitizer with UndefinedBehaviorSanitizer. Runtime tests cover signal masks and cleanup with an active scan pool, truncated streams and write failures. Two independent reviews covered the serial optimizations and worker lifetime. The latter identified a signal-handling race, now covered by the Linux interrupt test.

### Earlier verification with Blood 0.0.23

The earlier Linux amd64 executable matched the original Go, updated Go and previous Blood builds in all 207 offline cases per comparison. All 157 Blood release tests passed. Go tests, vet, the filter race tests for both implementations and the asset check passed. The native compression test passed all ten input permutations in both synchronous and threaded modes under ThreadSanitizer and AddressSanitizer with UBSan.

Regression tests cover missing gzip members, forced write failure, interrupted exports with partial file cleanup, incomplete multi-query responses, high user IDs on linked orders, and repeated values across changes of column context.

All 31 scenarios passed with 419 assertions on the same stripped Blood executable. The 28 Docker scenarios contributed 353 assertions. Direct DDEV and the generated provider contributed 45, and wp-env contributed 21. A separate query confirmed the final push interlock was present after the DDEV provider import. The WordPress and MariaDB fixtures ran in disposable local Docker projects. The timing runs used the original Go reference and the current Blood binary.

The DDEV and wp-env setups used separate project names, ports and a temporary home. Docker initially ran out of network ranges. Removing one completed fixture and moving the incomplete wp-env checkout’s untracked index file aside let setup finish. No test cases were skipped.

### Earlier verification of the sequential build

- Both the original and the updated Go executable matched the Blood executable on 207 offline cases. These cover command names, options, prompt input, errors, files and modes, runtime selection, provider callbacks, preflight and failure cleanup. Each comparison uses synthetic projects and stubbed tools.
- A separate 500-case generated flag check matched 499 cases exactly. In one malformed `init` invocation, the destination value started with a dash. Blood skipped the optional SSH alias lookup, while Go passed it to SSH. The CLI output, config bytes and exit status still matched. The comparison detected the extra stub invocation.
- A separate check covered 16 combinations of executable, command, existing file and runtime using synthetic credentials. Both updated implementations kept the injected values out of the config, generated files, stdout and stderr.
- All 151 Blood tests passed in release mode. The full Go suite and the application suite linked to the Blood filter both passed with the race detector. The runtime checks exercised 12 SSH stream cases and verified connection cleanup on SIGINT, SIGTERM and SIGHUP.
- An independent reviewer compared 240 generated table inventories and 45 plugin cases with Go. Separate tests compared three synthetic dump outputs and reports byte for byte with the same test key and clock. Normal runs deliberately randomize the pseudonyms.
- The original Go checkout passed 27 of 28 Docker scenarios, both DDEV scenarios and the wp-env scenario. Two assertions in the shop case saw a change to the source options table. A focused reproduction traced that change to the WordPress cron lock during media discovery. Both builds now suppress cron for that read. The scenario still compares every source table.
- The sequential Blood executable passed all 31 scenarios with 418 assertions across two isolated projects. They included all 28 Docker scenarios, direct DDEV pull, the generated DDEV provider and wp-env. The host and workstation used identical executable bytes.
- An isolated Boat box ran the public v0.10.0 release and a Blood toolchain smoke test. That release predates the checkout. Its timings are excluded from the comparison. The source checkout and private fixtures stayed on the local host.
- The Blood build expects UTF-8 CLI arguments and configuration text. It refuses undecodable database identifiers before import. A required prompt that reaches end of input returns an error. Credential persistence tests separately verify that `init` and `domains add` preserve saved settings without copying environment credentials into the project.

## Compatibility boundaries

The Blood writer produces concatenated gzip members. A single-member decoder can silently stop early. Use `gzip -dc` or another reader with multi-member support. For streamed pulls the built-in importer verifies every member and the total SQL length before changing the local database.

Blood validates the gzip trailer, so a truncated export that the original accepted now fails. Diagnostics omit live export output that may contain SQL values. A failed clone can leave a retained dump with stricter permissions (`0600`). The config editor keeps environment-only credentials out of YAML, and clone inserts missing database settings inside the PHP block even with a closing tag. Escaped JSON keys can trigger additional masking. Generated media can have different encodings and pixels, including reduced palettes on high-color GIFs. The multisite checks cover site colors, icons, logos and links.

Only Linux amd64 was exercised. The Go release workflow is unchanged. Matching the tested cases cannot establish identical behavior on every host, WordPress plugin or malformed input.
