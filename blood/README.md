# Blood CLI

The CLI starts at [main.blood](main.blood). Release builds target Linux and macOS 14.4 or newer on amd64 and arm64. Linux binaries are static. The macOS jobs run on Apple Silicon and also produce the Intel build. They set `MACOSX_DEPLOYMENT_TARGET=14.4` with `--target macos-arm64` or `--target macos-x64`. The compiler defaults to macOS 15.0. Blood is a pre-alpha toolchain. Verify a new environment on a disposable site before a push or clone.

## Build

Install [Blood v0.0.30](https://github.com/anomalyco/blood/releases/tag/v0.0.30), Clang and the development files for zlib and libdeflate. On arm64 the compiler requires Clang 18 or Apple Clang 17, or newer. On Debian and Ubuntu install `clang zlib1g-dev libdeflate-dev`. On Apple Silicon install Xcode command line tools and run `brew install libdeflate`. The [manifest](package.blood) pins the toolchain and [package.lock](package.lock) pins the Blood image, SVG and font packages. The first build needs access to those packages. From the repository root on Linux, run

```bash
(cd blood && blood -V && blood pkg fetch)
scripts/build-blood.sh --static
strip dist/wp-ssh-bridge
dist/wp-ssh-bridge version
```

Omit `--static` for a release build using the system libraries. Use `scripts/build-blood.sh --dev` for development. Set `BLOOD_CC` to a Clang executable if necessary. The default CPU target is generic.

For libraries outside the system search path, point `BLOOD_CC` at a Clang wrapper that passes `-I` for the directories containing `zlib.h` and `libdeflate.h`, and `-L` for their libraries. Export it before building or testing. The wrapper must forward all arguments to Clang.

The Linux static build needs static libc, zlib and libdeflate archives. This build runs in the Debian test image and on a host with a newer glibc. Keep the [libdeflate license](licenses/libdeflate.txt) alongside the binary when distributing it. The build script copies it to `dist/libdeflate.txt`. GNU ld can warn about dynamic loading in Blood's runtime. Release archives include the compiler notices and library licenses.

## Terminal help and completion

The Blood build uses the built-in `cli` package to generate command help, spelling suggestions and completion scripts. Use `wp-ssh-bridge pull -h` in a terminal for the short form or `wp-ssh-bridge pull --help` for the full page. Use `--help-all` to include hidden options and provider callbacks. For help in a pipe, use `wp-ssh-bridge help pull` or `wp-ssh-bridge help domains add`.

Direct transfers show the current phase and finish with elapsed time on success. Progress only appears on a terminal. The CLI checks stdout and stderr separately for color support. Set `NO_COLOR=1` or `TERM=dumb` to disable color. Help uses `COLUMNS` when available.

With the Blood executable on your path, load completion for the current Bash or Fish session with one of these commands.

```bash
# Bash
source <(wp-ssh-bridge completion bash)
# Fish
wp-ssh-bridge completion fish | source
```

For Zsh, save the output of `wp-ssh-bridge completion zsh` as `_wp-ssh-bridge` in a directory on `$fpath` before running `compinit`.

## Run the checks

Run `scripts/check-blood.sh` on Linux. It checks generated assets, runs the compiler, linter and tests, then builds a static binary for the CLI and runtime checks. On macOS use the native build. For Homebrew, export `CPATH="$(brew --prefix libdeflate)/include"` and `LIBRARY_PATH="$(brew --prefix libdeflate)/lib"` before running the compiler directly.

```bash
python3 scripts/generate-blood-assets.py --check
(cd blood && blood check --frozen && blood lint && blood test --release)
scripts/build-blood.sh
python3 scripts/compare-cli.py dist/wp-ssh-bridge
python3 scripts/test-blood-runtime.py dist/wp-ssh-bridge
```

To compare two versions, run `python3 scripts/compare-cli.py BASELINE CANDIDATE`. It checks exit status, stdout, stderr, file bytes, permissions, symlinks and calls to stubbed tools in disposable projects. The runtime checks feed compressed SQL through a stubbed SSH process and interrupt transfers to check connection cleanup. Append `--benchmark-against BASELINE` to the runtime check to compare elapsed time, CPU time, memory and output size on a larger synthetic shop export. See [the full pull benchmark](../e2e/README.md#test-a-prebuilt-executable) for WordPress measurements.

The Linux compression test checks the native writer against the staging reader with ten different input chunk orders. Choose available CPUs and run both modes under each sanitizer.

```bash
tmp=$(mktemp -d)
for sanitizer in thread address,undefined; do
  gcc -Wall -Wextra -Werror -g -O1 -no-pie -fsanitize="$sanitizer" \
    scripts/test-blood-compression.c -ldeflate -lz -pthread -o "$tmp/compression"
  taskset -c 4-7 "$tmp/compression"
  taskset -c 6 "$tmp/compression"
done
```

Use the [end-to-end environment](../e2e/README.md) to exercise actual WordPress installations, SSH and MariaDB. These commands reset disposable sites. The extra runtime scenarios require DDEV and wp-env.

```bash
WPSB_E2E_BINARY="$PWD/dist/wp-ssh-bridge" e2e/wpsb-e2e up
e2e/wpsb-e2e test
e2e/wpsb-e2e test ddev wp-env
```

## Implementation notes

- [project.blood](project.blood) selects a runtime and prepares one session. [pipeline.blood](pipeline.blood) orders the checks, transfers and cleanup. [platform.blood](platform.blood) routes operations to the local, SSH, database and media code.
- [export_stream.blood](export_stream.blood) consumes SSH output in memory. SQL goes through the statement reader and privacy rules before the gzip writer. Only a complete export with a valid gzip trailer, a successful source status, and a pseudonymization marker can replace the final dump. Keep raw SQL and row values out of files and diagnostics.
- [Parallel scanning](statement_parallel.blood) splits eligible 64 KiB to 4 MiB INSERT statements at verified row boundaries. Up to four tasks read the same identity and name data. The caller merges output and counts in row order. Rules, automatic field classification, key/value layouts and single-CPU runs retain the sequential path. New worker threads inherit a signal mask that keeps SSH and partial-file cleanup on the main thread.
- On Linux the writer starts a single compression thread once a pseudonymized stream reaches 256 KiB and at least two CPUs are available to the process. Two 256 KiB buffers hold rewritten bytes in order. When both are occupied, the filter waits. The writer drains the queue before the final sync and rename. On one CPU, on other operating systems or if worker creation fails, compression stays synchronous.
- Each 256 KiB block becomes a gzip member using libdeflate level 2. External readers must process every member, as `gzip -dc` does. Before importing a streamed export, staging validates member checksums and compares the total decoded byte count with the original filtered SQL length, including the final push interlock. This catches the loss of a whole member even if all remaining checksums pass.
- A filtered pull asks WP-CLI for base tables and columns containing names in one call. If the client rejects the query or returns an incomplete inventory, the CLI retries with separate calls.
- Names are folded to lower case and composed with `std.text.compose` before hashing, so precomposed and decomposed accents give the same name. The match still reports byte positions of the original text.
- Placeholder titles are drawn from the font's outlines with the `text.font` and `svg` packages. Characters the font lacks are left out.
- On a full pull, plugin cleanup requests local activation status without fetching update metadata. A rejected flag or unreadable response triggers the original listing. For local CSS rebuilds, one WP-CLI process reports multisite status and the registered and deferred command names. The CLI runs each detected builder separately, checks for loaded builder paths in case of conditional registration, and falls back to individual probes when discovery fails. Remote cache rebuilds are unchanged.
- The [C bindings](os.c) provide zlib, libdeflate, POSIX file operations, core dump suppression and emergency cleanup of detached SSH connections.
- Regenerate [assets.blood](assets.blood) with `python3 scripts/generate-blood-assets.py` after changing the [built-in assets](assets/). The generator accepts `--version`, `--commit` and `--date` for custom stamps. The script also packs [Go Bold](assets/go-bold.ttf) and its license into [media_font.blood](media_font.blood), and `--check` compares the unpacked font. The entity table is checked in with its generator in [scripts](../scripts/). Unicode properties come from the Blood standard library and follow the toolchain.
