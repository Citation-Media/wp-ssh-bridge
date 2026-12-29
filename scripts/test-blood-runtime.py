#!/usr/bin/env python3
"""Exercise the actual CLI with offline SSH streams and interrupts."""

import argparse
import errno
import gzip
import os
from pathlib import Path
import pty
import random
import re
import resource
import shutil
import signal
import statistics
import subprocess
import tempfile
import time

SQL = b"""-- dump
CREATE TABLE `wp_users` (
  `ID` bigint,
  `user_login` varchar(60),
  `user_pass` varchar(255),
  `user_nicename` varchar(50),
  `user_email` varchar(100),
  `user_url` varchar(100),
  `user_activation_key` varchar(255),
  `display_name` varchar(250)
);
INSERT INTO `wp_users` VALUES (1,'demo','original_password','','somebody@example.test','http://x','','Test Person');
CREATE TABLE `wp_options` (
  `option_id` bigint,
  `option_name` varchar(191),
  `option_value` longtext
);
INSERT INTO `wp_options` VALUES (1,'home','https://source.test');
-- Dump completed on 2025-01-01
"""
STUB = r'''#!/bin/sh
case "${0##*/}:$*" in
    "ddev:describe -j") echo '{"raw":{"type":"wordpress","primary_url":"https://demo.ddev.site"}}' ;;
    ddev:wp*)
        case " $* " in
            *" plugin list "*)
                case " $* " in
                    *" --skip-update-check "*)
                        echo quick >> "$HOME/operations"
                        case "$PROBE" in
                            rejected) exit 1 ;;
                            malformed) echo "missing list"; exit 0 ;;
                        esac ;;
                    *) echo legacy >> "$HOME/operations" ;;
                esac
                echo "[]" ;;
            *" eval "*)
                case " $* " in *" --skip-plugins "*|*" --skip-themes "*) exit 1 ;; esac
                echo probe >> "$HOME/operations"
                case "$PROBE" in
                    rejected) exit 1 ;;
                    malformed) echo "wpsb-builders={"; exit 0 ;;
                esac
                echo 'wpsb-builders={"network":true,"roots":["core","eval","elementor","acss"]}' ;;
            *" core is-installed --network "*) echo network >> "$HOME/operations" ;;
            *" elementor flush-css --network "*) echo elementor >> "$HOME/operations" ;;
            *" bricks regenerate_assets "*) echo bricks >> "$HOME/operations" ;;
            *" acss css regenerate "*) echo acss >> "$HOME/operations" ;;
        esac ;;
    ssh:*)
        case "$*" in
            *" -O exit "*) echo closed >> "$HOME/closed" ;;
            *"WP_SSH_REMOTE_PATH="*)
                if [ "$STATUS" = interrupt ]; then
                    echo ready > "$HOME/ready"
                    exec /bin/sleep 15
                fi ;;
            *"WP_SSH_WP_CLI_INFO"*) echo '{"php_binary_path":"/usr/bin/php","wp_cli_phar_path":"/usr/bin/wp"}' ;;
            *"reenable="*) echo reenable=; echo disable_functions= ;;
            *"wp-ssh-wp-cli-mode="*) echo 'wp-ssh-wp-cli-mode=wp' ;;
            *"wp-ssh-dump-stream"*)
                if [ "$CAPTURE" = 1 ]; then
                    for last do :; done
                    printf '%s' "$last" > "$HOME/export.cmd"
                fi
                /bin/cat "$HOME/payload"
                if [ "$STATUS" = streaming ]; then
                    echo ready > "$HOME/ready"
                    exec /bin/sleep 15
                fi
                if [ "$STATUS" != missing ]; then echo "wp-ssh-export-status=$STATUS" >&2; fi
                exit "$SSH_CODE" ;;
        esac ;;
    *) exit 0 ;;
esac
'''

HEADER = b"welcome\nwp-ssh-table-prefix=wp_\nwp-ssh-dump-stream dumps=1\n"


def stream_cases():
    data = gzip.compress(SQL)
    yield "valid", HEADER + data, True
    yield "logout", HEADER + data + b"logout\n", True
    yield "two dumps", HEADER.replace(b"dumps=1", b"dumps=2") + gzip.compress(SQL + b"-- Dump completed\n"), True
    yield "missing trailer", HEADER + data[:-8], False
    yield "wrong checksum", HEADER + data[:-8] + bytes(8), False
    yield "bad header", HEADER + b"not compressed", False
    yield "no users", HEADER + gzip.compress(b"-- Dump completed\n"), False
    yield "no prefix", HEADER.replace(b"=wp_", b"=") + data, False
    yield "incomplete dump", HEADER + gzip.compress(SQL.split(b"-- Dump completed")[0]), False
    for name in ("failed", "connection", "missing"):
        yield name, HEADER + data, False


def check_stream(root, command, env, name, payload, valid, *, expected=None, setup=None):
    (root / "payload").write_bytes(payload)
    status = {"failed": "5", "missing": "missing"}.get(name, "0")
    code = "6" if name == "connection" else "0"
    result = subprocess.run(command, cwd=root, env=dict(env, STATUS=status, SSH_CODE=code),
                            capture_output=True, timeout=10, preexec_fn=setup)
    path = root / ".ddev/.downloads/db.sql.gz"
    assert result.returncode == (0 if valid else 1), name
    assert path.exists() == valid and not Path(f"{path}.partial").exists(), name
    data = result.stdout + result.stderr
    if valid:
        plain = gzip.decompress(path.read_bytes())
        if expected is not None:
            assert expected in plain, name
        assert b"wp_ssh_bridge_pseudonymized" in plain and b"user-1@example.invalid" in plain, name
        assert path.stat().st_mode & 0o777 == 0o600, name
        data += plain
    assert b"somebody@example.test" not in data and b"original_password" not in data, name


LOCAL_STUB = r'''#!/bin/sh
case "${0##*/}:$*" in
    "ddev:describe -j") echo '{"raw":{"type":"wordpress","primary_url":"https://demo.ddev.site"}}'; exit ;;
    "wp-env:status --json") printf '{"runtime":"docker","status":"running","installPath":"%s"}\n' "$HOME"; exit ;;
    ssh:*) echo ssh >> actions; exit 1 ;;
esac
case " $* " in
    *" core is-installed "*) exit 0 ;;
    *" config get table_prefix "*) echo wp_ ;;
    *" db query "*siteurl*)
        if [ "$SCENARIO" = changed ] && [ -f exported ]; then echo 'wrong'; exit; fi
        printf 'https://local.test\t0\n' ;;
    *" db query "*"SHOW FULL TABLES"*)
        printf '%s\tBASE TABLE\n' wp_users wp_options wp_other_users wp_other_options foreign
        if [ "$SCENARIO" = extra ] && [ -f exported ]; then echo wp_extra; fi ;;
    *" db query "*wp_ssh_bridge_pseudonymized*) echo '2026-01-02T03:04:05Z' ;;
    *" db query "*) exit 1 ;;
    *" db export "*)
        case " $* " in *" --tables=wp_users,wp_options "*) ;; *) exit 1 ;; esac
        touch exported
        cat "$HOME/input"
        if [ "$SCENARIO" = export ]; then echo 'private fixture' >&2; exit 7; fi ;;
    *" maintenance-mode is-active "*) [ "$SCENARIO" = active ] ;;
    *" maintenance-mode activate "*) echo activate >> actions ;;
    *" maintenance-mode deactivate "*) echo deactivate >> actions ;;
    *" db import "*)
        echo import >> actions
        for path in "$@"; do :; done
        case "$path" in
            /var/www/html/*) path="$TREE/${path#/var/www/html/}" ;;
            *) [ "$MODE" = standalone ] || exit 1 ;;
        esac
        grep -q wp_ssh_bridge_pseudonymized "$path" || exit 1
        grep -q user-1@example.invalid "$path" || exit 1
        if [ "$SCENARIO" = import ]; then echo 'private fixture' >&2; exit 8; fi ;;
    *" cache flush "*) echo flush >> actions ;;
    *) exit 1 ;;
esac
'''


def check_local_rewrite(binary):
    # Exercise the actual filter and container paths with a synthetic export.
    for mode in ("ddev", "wp-env", "standalone"):
        with tempfile.TemporaryDirectory(prefix="wpsb local '") as tmp:
            root = Path(tmp).resolve()
            tree = root
            if mode == "ddev":
                (root / ".ddev").mkdir()
                (root / ".ddev/config.yaml").write_text("type: wordpress\ndocroot: public\n")
            elif mode == "wp-env":
                (root / ".wp-env.json").write_text("{}")
                tree = root / "WordPress"
                tree.mkdir()
            for name in ("ssh", "ddev", "wp-env", "wp"):
                (root / name).write_text(LOCAL_STUB)
                (root / name).chmod(0o755)
            (root / "input").write_bytes(SQL)
            env = dict(PATH=f"{root}:{os.defpath}", HOME=str(root), TREE=str(tree), MODE=mode,
                       WP_SSH_SKIP_PSEUDONYMIZE="true", WP_SSH_LOCAL_ADMIN="none", LC_ALL="C")
            for scenario, expected in (
                ("preview", []), ("changed", ["activate", "deactivate"]),
                ("extra", ["activate", "deactivate"]), ("export", ["activate", "deactivate"]),
                ("import", ["activate", "import", "deactivate"]),
                ("active", ["import", "flush"]), ("apply", ["activate", "import", "flush", "deactivate"])
            ):
                (root / "exported").unlink(missing_ok=True)
                actions = root / "actions"
                actions.write_text("")
                cmd = [binary, "pseudonymize", "--integration", mode]
                if scenario != "preview":
                    cmd.extend(["--apply", "https://local.test"])
                proc = subprocess.run(cmd, cwd=root, env=dict(env, SCENARIO=scenario),
                                      capture_output=True, timeout=15)
                output = proc.stdout + proc.stderr
                assert (proc.returncode == 0) == (scenario in ("preview", "active", "apply")), (mode, scenario, output)
                assert actions.read_text().split() == expected, (mode, scenario, output)
                assert b"private fixture" not in output and b"somebody@example.test" not in output
                assert not list(root.rglob("pseudonymize-*"))


def check_inventory(root, command, env):
    # Exercise the generated shell fragment against clients that accept,
    # reject or silently truncate a query containing multiple statements.
    check_stream(root, command, dict(env, CAPTURE="1"), *next(stream_cases()))
    script = (root / "export.cmd").read_text()
    start = script.index("wp_ssh_prefix=$(")
    end = script.index(' if [ -z "$wp_ssh_prefix" ]', start)
    mock = r'''
    tables() {
        printf '%s\tBASE TABLE\n' wp_users wp_form wp_shop_users wp_shop_options foreign
    }
    wp_ssh_wp() {
        case "$*" in
            *"config get table_prefix"*) echo wp_ ;;
            *"wpsb-end"*)
                echo batch >> calls
                case "$mode" in
                    ok) tables; printf 'wp_form\twpsb-person\nwpsb-end\n' ;;
                    partial) tables ;;
                    last) echo wpsb-end ;;
                    reject) return 1 ;;
                esac ;;
            *"SHOW FULL TABLES"*) echo list >> calls; tables ;;
            *"information_schema.COLUMNS"*) echo people >> calls; echo wp_form ;;
            *) return 1 ;;
        esac
    }
    '''
    test = mock + script[start:end] + '\nprintf "%s\\n%s\\n" "$wp_ssh_tables" "$wp_ssh_people"'
    for mode in ("ok", "partial", "last", "reject"):
        calls = root / "calls"
        calls.unlink(missing_ok=True)
        output = subprocess.check_output(["/bin/sh", "-eu", "-c", test], cwd=root,
                                         env=dict(env, PATH=os.defpath, mode=mode), timeout=5)
        assert output.split() == [b"wp-ssh-table-prefix=wp_", b"wp_users,wp_form", b"wp_form"], mode
        assert calls.read_text().split() == (["batch"] if mode == "ok" else ["batch", "list", "people"]), mode


def check_pull_probes(root, binary, env):
    # Exercise the actual WP-CLI argv and output routing through DDEV.
    (root / "public").mkdir()
    (root / "public/wp-config.php").write_text("<?php\n$table_prefix = 'wp_';\n")
    with (root / ".ddev/wp-ssh.yaml").open("a") as config:
        config.write("local_admin: none\nskip_search_replace: true\n")
    (root / "payload").write_bytes(HEADER + gzip.compress(SQL))
    operations = root / "operations"
    for probe in ("ok", "rejected", "malformed"):
        operations.unlink(missing_ok=True)
        subprocess.run([binary, "pull", "--silent", "--skip-files"], cwd=root,
                       env=dict(env, PROBE=probe, STATUS="0", SSH_CODE="0"),
                       stdout=subprocess.DEVNULL, check=True, timeout=10)
        expected = ["quick", "probe", "elementor", "acss"] if probe == "ok" else [
            "quick", "legacy", "probe", "network", "elementor", "bricks", "acss"]
        assert operations.read_text().split() == expected, (probe, operations.read_text())


def terminal_run(root, binary, env, *args, status=0, **extra):
    # A real terminal for output, never for input or confirmations.
    reader, writer = pty.openpty()
    try:
        try:
            result = subprocess.run([binary, *args], cwd=root, stdin=subprocess.DEVNULL,
                                    stdout=writer, stderr=writer, timeout=10,
                                    env={"TERM": "xterm", **env, **extra})
        finally:
            os.close(writer)
        output = bytearray()
        while True:
            try:
                chunk = os.read(reader, 4096)
            except OSError as err:
                if err.errno == errno.EIO:
                    break
                raise
            if not chunk:
                break
            output.extend(chunk)
    finally:
        os.close(reader)
    text = output.decode().replace("\r\n", "\n")
    assert result.returncode == status, (args, text)
    return text


def check_terminal(root, binary, env):
    page = terminal_run(root, binary, env, "pull", "-h")
    assert "\x1b[" in page and "--skip-files" in page and "--db-password" not in page
    page = terminal_run(root, binary, env, "pull", "--help", NO_COLOR="1")
    assert "\x1b" not in page and "Privacy:" in page and "--local-admin" in page
    assert "--allow-pseudonymized-push" not in page
    dumb = terminal_run(root, binary, dict(env, TERM="dumb"), "push", "-h")
    assert "\x1b" not in dumb and "--push-destination" in dumb
    typo = terminal_run(root, binary, env, "pull", "--skip-fils=private", status=1)
    assert "--skip-files" in typo and "private" not in typo
    assert "'pull'" in terminal_run(root, binary, env, "pul", status=1)
    assert "db-pull" in terminal_run(root, binary, env, "provider", "--help-all")
    command = ["pull", "--skip-files", "--silent"]
    run_env = dict(env, STATUS="0", SSH_CODE="0", NO_COLOR="1")
    text = terminal_run(root, binary, run_env, *command)
    assert re.findall(r"^\[(\d/\d)\]", text, re.M) == ["1/4", "2/4", "3/4", "4/4"], text
    assert "Pull complete in " in text and "\x1b" not in text and "original_password" not in text
    failed = terminal_run(root, binary, dict(run_env, STATUS="5"), *command, status=1)
    assert "[2/4]" in failed and "[3/4]" not in failed and "Pull complete" not in failed
    for shell in ("bash", "zsh", "fish"):
        script = subprocess.check_output([binary, "completion", shell], cwd=root, env=env, timeout=10)
        assert b"wp-ssh-bridge" in script and b"skip-files" in script and b"\x1b" not in script
        if shutil.which(shell):
            subprocess.run([shell, "-n"], input=script, check=True, timeout=10)


def check_large_export(root, command, env):
    # Cross multiple compression blocks with identifiable, incompressible
    # data. Compare the entire sequence to catch dropped or reordered bytes.
    rng = random.Random(42)
    # Start the native scan pool before interrupt and write-failure tests.
    body = b"CREATE TABLE `wp_plugin` (\n  `body` longtext\n);\n"
    body += b"INSERT INTO `wp_plugin` VALUES   " + b",".join(
        b"('plain row %d with ),( inside')" % i for i in range(4096)
    ) + b";\n"
    body += b"".join(b"-- " + rng.randbytes(1024).hex().encode() + b"\n" for _ in range(1536))
    payload = HEADER + gzip.compress(SQL.replace(b"-- Dump completed", body + b"-- Dump completed"), 1)
    check_stream(root, command, env, "large", payload, True, expected=body)
    check_stream(root, command, env, "late truncation", payload[:-8], False)

    def limit_output():
        # Force a write failure after compression starts. The CLI must
        # report the error, unblock the producer and remove the partial.
        signal.signal(signal.SIGXFSZ, signal.SIG_IGN)
        resource.setrlimit(resource.RLIMIT_FSIZE, (512 * 1024, 512 * 1024))

    check_stream(root, command, env, "write failure", payload, False, setup=limit_output)
    # Hold the SSH pipe open before the trailer, with a live writer.
    (root / "payload").write_bytes(payload[:-8])
    for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        check_interrupt(root, command, env, sig, streaming=True)


def check_interrupt(root, command, env, sig, streaming=False):
    ready = root / "ready"
    closed = root / "closed"
    ready.unlink(missing_ok=True)
    closed.unlink(missing_ok=True)
    phase = "streaming" if streaming else "interrupt"
    with subprocess.Popen(command, cwd=root, env=dict(env, STATUS=phase),
                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True) as proc:
        try:
            deadline = time.monotonic() + 5
            while not ready.exists() and time.monotonic() < deadline:
                time.sleep(0.01)
            assert ready.exists(), sig
            if streaming:
                assert (root / ".ddev/.downloads/db.sql.gz.partial").stat().st_size > 256 * 1024
                # Every native worker must leave SSH cleanup to the main thread.
                mask = sum(1 << (s - 1) for s in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP))
                for status in Path(f"/proc/{proc.pid}/task").glob("*/status"):
                    if status.parent.name != str(proc.pid):
                        blocked = int(status.read_text().split("SigBlk:")[1].split()[0], 16)
                        assert blocked & mask == mask, (status, blocked)
            proc.send_signal(sig)
            assert proc.wait(timeout=8) == -sig, sig
            assert closed.read_text().strip() == "closed", sig
            if streaming:
                assert not (root / ".ddev/.downloads/db.sql.gz").exists()
                assert not (root / ".ddev/.downloads/db.sql.gz.partial").exists()
        finally:
            # Only the isolated test process group, including the sleeping stub.
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass


def benchmark_export(root, env, binaries, guests, cycles, plugin):
    """Compare complete executables, including each build's gzip implementation."""
    rows = 131072
    with (root / "payload").open("wb") as stream:
        stream.write(HEADER)
        with gzip.GzipFile(fileobj=stream, mode="wb", compresslevel=1, mtime=0) as writer:
            writer.write(SQL.split(b"-- Dump completed")[0])
            tables = (
                ("wp_wc_orders", "id status customer_id billing_email ip_address customer_note user_agent transaction_id",
                 "({0},'wc-completed',0,'guest{1}@real.test','203.0.113.1','Leave at door','Browser','tx-{0}')"),
                ("wp_wc_order_addresses", "id order_id address_type first_name last_name city country email "
                 "address_1 address_2 company phone postcode",
                 "({0},{0},'shipping','Greta','Guest','Hamburg','DE',NULL,'Example 123','','','123456789','12345')"),
            )
            if plugin:
                # Match PluginUnique with six-digit IDs and updated PHP byte counts.
                values = (
                    r"""({0},'Contact Anna Real at guest{0}@real.test',"""
                    r"""'a:1:{{s:1:\"x\";s:39:\"a:1:{{s:1:\"e\";s:17:\"{0:06d}@real.test.\";}}\";}}',"""
                    r"""'{{\"phone\":\"0170 7654321\",\"note\":\"mail g{0:06d}\\u0040real.test\"}}')"""
                )
                tables = [("wp_custom", "id plain nested json", values)]
            for table, columns, values in tables:
                fields = ",\n".join(f"  `{col}` text" for col in columns.split())
                writer.write(f"CREATE TABLE `{table}` (\n{fields}\n);\n".encode())
                for start in range(1, rows + 1, 512):
                    batch = ",\n".join(values.format(i, i % guests) for i in range(start, start + 512))
                    writer.write(f"INSERT INTO `{table}` VALUES\n{batch};\n".encode())
            writer.write(b"-- Dump completed on 2025-01-01\n")
            print(f"Uncompressed SQL bytes: {writer.tell()}")

    samples = [[] for _ in binaries]
    path = root / ".ddev/.downloads/db.sql.gz"
    # One warm-up, then six rounds. Each of three builds runs twice
    # in every position and every pair runs in both orders equally often.
    rounds = [(0, 1), (1, 0)] * 3 if len(binaries) == 2 else [
        (0, 1, 2), (2, 1, 0), (1, 2, 0), (0, 2, 1), (2, 0, 1), (1, 0, 2)]
    for pair, order in enumerate([range(len(binaries)), *(rounds * cycles)]):
        for i in order:
            path.unlink(missing_ok=True)
            started = time.monotonic()
            with subprocess.Popen([binaries[i], "provider", "db-pull"], cwd=root,
                                  env=dict(env, STATUS="0", SSH_CODE="0"),
                                  stdout=subprocess.DEVNULL) as proc:
                _, status, usage = os.wait4(proc.pid, 0)
                elapsed = time.monotonic() - started
                proc.returncode = os.waitstatus_to_exitcode(status)
                if proc.returncode:
                    raise SystemExit(f"Export failed for {binaries[i]}")
            # Validate the archive outside the timing interval.
            orders = addresses = contacts = 0
            marked = False
            with gzip.open(path) as result:
                for line in result:
                    orders += line.count(b"'wc-completed'")
                    addresses += line.count(b"'shipping'")
                    assert b"real.test" not in line and b"Greta" not in line
                    if plugin:
                        assert b"0170 7654321" not in line
                        for number in re.findall(rb"\((\d+),'Contact ", line):
                            contacts += 1
                            assert int(number) == contacts
                    marked |= b"wp_ssh_bridge_pseudonymized" in line
            assert marked
            assert (contacts == rows if plugin else orders == addresses == rows)
            if pair:
                peak = usage.ru_maxrss / (1024 ** 2 if os.uname().sysname == "Darwin" else 1024)
                samples[i].append((elapsed, usage.ru_utime + usage.ru_stime, peak, path.stat().st_size))
    print("executable   elapsed s   CPU s   peak MiB   gzip bytes")
    names = ("base", "candidate") if len(binaries) == 2 else ("base", "previous", "candidate")
    for name, results in zip(names, samples):
        elapsed, cpu, peak, size = map(statistics.median, zip(*results))
        print(f"{name:<12} {elapsed:9.3f} {cpu:7.3f} {peak:10.1f} {size:12.0f}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--benchmark-against", type=Path, metavar="BASELINE",
                        help="also measure full compressed exports against a second executable")
    parser.add_argument("--previous", type=Path, help="include a third build in the benchmark")
    parser.add_argument("--plugin", action="store_true", help="benchmark distinct plain, PHP and JSON plugin values")
    parser.add_argument("--guests", type=int, default=4096, help="number of distinct guest addresses")
    parser.add_argument("--cycles", type=int, default=1, help="sets of six balanced benchmark rounds")
    args = parser.parse_args()
    if args.cycles < 1:
        parser.error("--cycles must be positive")
    if args.guests < 1 or args.guests > 131072:
        parser.error("--guests must be between 1 and 131072")
    if args.plugin and not args.benchmark_against:
        parser.error("--plugin needs --benchmark-against")
    if args.previous and not args.benchmark_against:
        parser.error("--previous needs --benchmark-against")
    check_local_rewrite(args.binary.resolve())
    command = [args.binary.resolve(), "provider", "db-pull"]
    with tempfile.TemporaryDirectory(prefix="wpsb-runtime-") as tmp:
        root = Path(tmp)
        for name in ("ssh", "ddev", "rsync", "wp"):
            (root / name).write_text(STUB)
            (root / name).chmod(0o755)
        (root / ".ddev").mkdir()
        (root / ".ddev/config.yaml").write_text("type: wordpress\ndocroot: public\n")
        (root / ".ddev/wp-ssh.yaml").write_text("pull_destination: host\npull_remote_path: /site\n")
        env = dict(HOME=tmp, PATH=tmp, LC_ALL="C", TMPDIR=tmp)
        for case in stream_cases():
            check_stream(root, command, env, *case)
        check_inventory(root, command, env)
        for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
            check_interrupt(root, command, env, sig)
        if args.benchmark_against:
            binaries = [args.benchmark_against.resolve()]
            if args.previous:
                binaries.append(args.previous.resolve())
            benchmark_export(root, env, [*binaries, args.binary.resolve()], args.guests, args.cycles, args.plugin)
        check_large_export(root, command, env)
        check_pull_probes(root, command[0], env)
        check_terminal(root, command[0], env)
    print("All local rewrite, export stream, SSH cleanup, pull probe and terminal checks passed")


if __name__ == "__main__":
    main()
