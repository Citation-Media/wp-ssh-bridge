#!/usr/bin/env python3
"""Run CLI scenarios offline. Optionally compare two builds with matching version stamps.

Usage: python3 scripts/compare-cli.py [BASE] CANDIDATE
Real transfers and database assertions belong to e2e/wpsb-e2e.
"""

import argparse
import json
import shlex
import shutil
import stat
import subprocess
import tempfile
from dataclasses import dataclass, field
from pathlib import Path


@dataclass
class Case:
    command: str
    exit_code: int = 0
    files: dict = field(default_factory=dict)
    env: dict = field(default_factory=dict)
    stdin: str = ""


DDEV = {".ddev/config.yaml": "type: wordpress\ndocroot: public\nadditional_hostnames: [old]\n"}
WPENV = {".wp-env.json": '{"plugins":["./plugin"]}'}
SOURCE = "--destination deploy@source.test:2222 --remote-path /site"
NOOP = "--silent --skip-db --skip-files " + SOURCE
MAPPINGS = """domain_replacements:
  - old: example.test
    new: local.test
push_domain_replacements:
  - old: local.test
    new: example.test
pseudonymize_rules:
  - table: leads
    columns: "address=email"
    user_column: owner
  - table: logs
    drop: true
"""


def cases(project):
    for command in ("", "help", "--help", "-h", "version", "version --short",
                    "version -short=true", "version --short=false", "version -- --short",
                    "version --short --short=0", "version positional --short",
                    "version --short=T", "version --short=FALSE"):
        yield Case(command)
    for command in ("bad-command", "'a\"b'", "migrate", "provider", "provider invalid", "domains",
                    "domains invalid", "domains configure", "plugins", "plugins remove", "plugins remove a b",
                    "version --short=nope", "version --short=TrUe", "version ---short",
                    "pull --clone", "push --db-host x",
                    "init --skip-db", "init --skip-files", "init --skip-import",
                    "provider install extra", "provider install", "provider generate --kind bad",
                    "provider generate --kind 'Usage of X'", "domains add --old old --integration bad",
                    "provider generate --provider ''", "provider generate --provider bad/name",
                    "domains add --old a", "domains add --old a --new b --direction invalid",
                    "domains add --old 'a\nb' --new b", "init --integration bad --silent",
                    "init --silent --integration ddev", "init --silent --integration wp-env"):
        yield Case(command, 1)
    for command in ("version", "init", "pull", "push", "clone", "provider install",
                    "provider generate", "provider info", "domains list", "domains add",
                    "config show", "config set", "plugins list", "plugins block", "pseudonymize", "plugins remove"):
        yield Case(command + " --help", 1)
        yield Case(command + " --unknown", 1)
    for callback in ("info", "auth", "db-pull", "files-pull", "files-import", "post-pull",
                     "db-push", "files-push", "post-push"):
        yield Case("provider " + callback, 1)
    for kind in ("provider", "hook", "all"):
        yield Case("provider generate --kind " + kind)
        yield Case(f"""provider generate --kind={kind} --provider my-site --binary "/Bob's folder/cli" """)
    yield Case("provider generate --binary ''")
    yield Case("provider generate --binary ./node_modules/.bin/wp-ssh-bridge --kind all")
    yield Case("""provider generate --binary 'a"b \t c\\d' --kind all""")
    yield Case("provider generate --kind=bad --kind=hook")
    yield Case("provider generate --kind=hook -- --kind=bad")
    yield Case("init --silent")
    overrides = {"WP_SSH_ALLOW_PSEUDONYMIZED_PUSH": "true", "WP_SSH_SKIP_PSEUDONYMIZE": "true",
                 "WP_SSH_CLONE_DB_PASSWORD": "fixture", "WP_SSH_LOCAL_ADMIN": "developer:fixture"}
    for command in ("init --silent", "domains add --old old.test --new new.test"):
        yield Case(command + " --integration standalone", env=overrides)
    for option in ("--local-admin developer:fixture", "--allow-pseudonymized-push", "--skip-pseudonymize"):
        yield Case("init --silent " + option, 1)
    yield Case("init --silent --config-file 'settings/site one.yaml' --user deploy")
    yield Case("init --silent --integration standalone --host site.test --port 22 --user a "
               "--remote-path '/srv/site files' --push-destination target --push-remote-path /live "
               "--push-url https://example.test --plugin-remove-file config/plugins.txt "
               "--local-wp-path public --local-url https://local.test --db-reset installation "
               "--skip-placeholders --skip-cache-rebuild --skip-search-replace --clone-images")
    yield Case("init --silent --destination ssh://deploy@site.test:222 --remote-path /home/wp",
               files={".wp-ssh.yaml": "pull_user: old\npull_host: old.test\n"})
    yield Case("init --silent --project-root site --config-file alt.yaml",
               files={"site/alt.yaml": "integration: standalone\nprovider: demo\n",
                      "site/.wp-ssh.yaml": "integration: bad\n"})
    yield Case("init --silent --provider cli --remote-path /override",
               files={"env.yaml": "pull_host: old.test\npull_user: old\nprovider: file\n"},
               env={"WP_SSH_CONFIG_FILE": "env.yaml", "WP_SSH_PULL_DESTINATION": "alias",
                    "WP_SSH_PROVIDER": "env", "WP_SSH_PULL_REMOTE_PATH": "/env",
                    "WP_SSH_PULL_CLONE_IMAGES": "true", "WP_SSH_PSEUDONYMIZE_KEEP_USER_IDS": "2,3"})
    yield Case("init", stdin="\nalias\n/site\n\npublic\nmaybe\nyes\nno\nno\n")
    for bad in ("--destination 'bad host'", "--destination alias --user x",
                "--push-destination target --push-host bad", "--destination host:abc",
                "--destination ssh://host/path", "--destination '[::1]'",
                "--port bad", "--remote-path relative", "--push-remote-tmp-dir relative",
                "--db-reset invalid", "--local-admin broken", "--host"):
        yield Case("init --silent " + bad, 1)
    for config in ("unexpected: 1", "invalid line", "  pull_host: nested",
                   "pseudonymize_email_domain: invalid", "pseudonymize_keep_user_ids: x",
                   "pseudonymize_rules:\n  - table: leads\n    columns: field=invalid",
                   "pull_domain_replacements:\n  - old: missing"):
        yield Case("init --silent", 1, {".wp-ssh.yaml": config + "\n"})
    yield Case("domains list")
    yield Case("domains list --config-file alt.yaml", files={"alt.yaml": MAPPINGS})
    yield Case("domains list", files={".wp-ssh.yaml": 'pull_domain_replacements:\n'
                                      '  - old: "b\\u00fccher.test"\n    new: "neu.test"\n'})
    yield Case("domains list", files={".wp-ssh.yaml": """domain_replacements:
  - old: `https://shop.test`
    new: 'x'
  - old: "shop\\x2etest"
    new: "https:\\/\\/local.test"
"""})
    for direction in ("pull", "push", "both"):
        yield Case(f"domains add --direction {direction} --old example.test --new local.test",
                   files={".wp-ssh.yaml": MAPPINGS})
        yield Case(f"domains add --direction {direction} --old foo.test --new bar.test")
    yield Case("domains add --old live.test --new new.ddev.site", files=DDEV)
    yield Case("provider install --provider custom --binary ./bin/wp-ssh-bridge", files=DDEV)
    yield Case("provider info", files=DDEV)
    yield Case("provider info --integration standalone", files=DDEV)
    yield Case("provider info --integration ddev", 1)
    yield Case("provider db-pull", 1, {**DDEV, ".ddev/wp-ssh.yaml": "skip_pseudonymize: true\n"})
    yield Case("init --silent " + SOURCE, files=DDEV)
    for suffix in ("", "/public/../public", "/../other"):
        yield Case("init --silent --local-wp-path " + shlex.quote(str(project) + suffix), files=DDEV)
    yield Case("init --silent --integration standalone", files={**DDEV, **WPENV})
    yield Case("init --silent --integration ddev", 1, DDEV, {"DDEV_FAIL": "1"})
    yield Case("init --silent", 1, WPENV, {"WPENV_FAIL": "1"})
    yield Case("pull --skip-db --skip-files " + SOURCE, 1, DDEV, stdin="no\n")
    yield Case("pull --skip-db --skip-files --yes -y=false " + SOURCE, 1, DDEV, stdin="no\n")
    yield Case("push --skip-files --skip-db -y " + SOURCE, files=DDEV)
    yield Case("pull --integration wpenv " + NOOP, files=WPENV)
    yield Case("push " + NOOP, 1, WPENV)
    yield Case("clone " + NOOP, 1, WPENV)
    yield Case("clone " + NOOP, 1, DDEV)
    for command in ("pull", "clone", "push"):
        yield Case(command + " --silent", 1)
        yield Case(command + " " + NOOP)
    yield Case("clone " + NOOP + " --clean-target --db-host db --db-name site "
               "--db-user deploy --db-password synthetic --db-prefix new_")
    yield Case("clone --silent " + SOURCE, 1)
    yield Case("clone " + NOOP + " --db-host db", 1)
    yield Case("pull --silent --skip-pseudonymize " + SOURCE, 1)
    yield Case("pull --silent -y --skip-db " + SOURCE, 1, env={"WP_SSH_SKIP_PSEUDONYMIZE": "1"})
    yield Case("pull --silent --skip-files --skip-import " + SOURCE, 1)
    yield Case("push --silent --skip-db " + SOURCE, 1)
    transfer = "push --silent --skip-db " + SOURCE
    yield Case(transfer, env={"MOCK_TRANSFER": "ok"})
    yield Case(transfer + " --skip-maintenance-mode", env={"MOCK_TRANSFER": "ok"})
    yield Case(transfer, 1, env={"MOCK_TRANSFER": "fail"})
    yield Case(transfer, 1, env={"MOCK_TRANSFER": "fail-cleanup"})
    for command in ("pull --allow-pseudonymized-push", "clone --allow-pseudonymized-push",
                    "clone --skip-pseudonymize", "clone --local-admin none",
                    "clone --skip-placeholders", "push --skip-import", "push --skip-placeholders",
                    "push --db-reset none", "push --local-admin none", "push --skip-pseudonymize",
                    "push --push-port 222"):
        yield Case(command + " " + NOOP, 1)
    # Record the exact remote shell checks and stop at the fake SSH host.
    pull = "pull_destination: source\npull_remote_path: /site\n"
    push = "push_destination: target\npush_remote_path: /destination\n"
    for config in ("", "push_user: only\n", pull + "push_port: 22\n", pull, push, pull + push):
        yield Case("provider auth", 1, {**DDEV, ".ddev/wp-ssh.yaml": config},
                   {"MOCK_TRANSFER": "preflight"})
    yield Case("provider auth", files={**DDEV, ".ddev/wp-ssh.yaml": pull + push},
               env={"MOCK_TRANSFER": "ok"})
    yield Case("push --silent --skip-files " + SOURCE, 1, env={"MOCK_TRANSFER": "pseudonyms"})
    # A successful WP-CLI lookup means the administrator already exists,
    # even if a diagnostic before the ID contains non-UTF-8 bytes.
    yield Case("provider post-pull", files={
        **DDEV, "public/wp-config.php": "<?php\n",
        ".ddev/wp-ssh.yaml": "skip_search_replace: true\nskip_cache_rebuild: true\n",
    }, env={"MOCK_TRANSFER": "pseudonyms", "MOCK_DDEV_WP": "1"})
    # Post-pull cleans the configured site. Only the explicit plugin removal
    # commands honor a positional WordPress root.
    yield Case("provider post-pull other", files={
        **DDEV, "public/wp-config.php": "<?php\n", "other/wp-config.php": "<?php\n",
        ".ddev/wp-ssh.yaml": "skip_search_replace: true\nskip_cache_rebuild: true\n"
                             "local_admin: none\nplugin_remove_file: blocked.txt\n",
        "blocked.txt": "worker\n",
    }, env={"MOCK_DDEV_WP": "1"})
    for subcommand in ("db-pull", "files-pull", "db-push", "files-push"):
        yield Case("provider " + subcommand, 1,
                   {**DDEV, ".ddev/wp-ssh.yaml": pull + push, "public/wp-config.php": ""},
                   {"MOCK_TRANSFER": "preflight"})
    for command in ("pull", "push", "clone"):
        for skip in ("", "--skip-db", "--skip-files"):
            args = f"{command} --silent --destination source --remote-path \"/srv/O'Neil///\" {skip}"
            if command == "clone":
                args += " --db-host db --db-name demo --db-user user --db-password synthetic"
            yield Case(args, 1, env={"MOCK_TRANSFER": "preflight"})
    plugins = {".wp-ssh.yaml": "plugin_remove_file: blocked.txt\n", "public/wp-config.php": ""}
    yield Case("config schema")
    yield Case("config show", files={".wp-ssh.yaml": MAPPINGS + "local_admin: dev:fixture\nclone_db_password: fixture\n"})
    yield Case("config set skip_placeholders true", files={".wp-ssh.yaml": MAPPINGS})
    yield Case("config set --config-file other.yaml pull_destination ssh-alias")
    yield Case("config set plugin_remove_file blocked.txt", files=DDEV)
    yield Case("config unset plugin_remove_file", files=plugins)
    yield Case("config unset pull_domain_replacements", files={".wp-ssh.yaml": MAPPINGS})
    yield Case("config set pseudonymize_rules '- table: forms\n  drop: true'", files={".wp-ssh.yaml": MAPPINGS})
    yield Case("config set push_domain_replacements '- old: a.test\n  new: b.test'")
    yield Case("config set local_admin none")
    yield Case("plugins block foo", 1, plugins, {"WP_SSH_PULL_PLUGIN_REMOVE_FILE": "alt.txt"})
    for command in ("config set skip_pseudonymize maybe", "config set local_admin dev:fixture",
                    "config set db_reset unknown", "config unset unknown", "config set pseudonymize_rules value",
                    "plugins unblock updraftplus", "plugins block ../bad", "plugins block custom",
                    "pseudonymize stray", "pseudonymize --apply"):
        yield Case(command, 1)
    yield Case("plugins block custom", files=plugins)
    yield Case("plugins blocked", files=plugins)
    for runtime in ({}, DDEV, WPENV):
        config = ".ddev/wp-ssh.yaml" if runtime == DDEV else ".wp-ssh.yaml"
        files = {**runtime, config: "plugin_remove_file: blocked.txt\n", "blocked.txt": "custom/plugin.php\nworker\n"}
        yield Case("plugins list --json", files=files, env={"MOCK_DDEV_WP": "1"})

    for command in ("plugins list", "plugins block custom", "plugins unblock custom"):
        yield Case(command, files={**plugins, "blocked.txt": "# keep\ncustom/plugin.php # note\nother\n"})
    yield Case("plugins remove public", files={**plugins, "blocked.txt": "custom/plugin.php\n"})
    yield Case("plugins remove public", 1, {**plugins, "blocked.txt": "invalid plugin\n"})
    yield Case("plugins remove", files={**WPENV, "WordPress/wp-config.php": ""})
    for mount in ({"plugins": ["./worker"]}, {"themes": ["./theme"]},
                  {"mappings": {"wp-content/plugins/worker": "./worker"}}):
        yield Case("plugins remove", files={
            ".wp-env.json": json.dumps(mount),
            ".wp-ssh.yaml": "plugin_remove_file: blocked.txt\n",
            "WordPress/wp-config.php": "", "blocked.txt": "worker\n",
        })
    for blocklist in ("custom.php # legacy comment\n", "worker/main.php\nworker\ncustom.php\n",
                      "worker\r\ncustom\r\n", b"worker # \xff\n"):
        yield Case("plugins remove public", files={**plugins, "blocked.txt": blocklist})
    yield Case("plugins remove --project-root sub", 1, {**DDEV, "sub/wp-config.php": ""})


# The stubs are the entire PATH. Record WP-CLI calls so two identical success
# messages cannot hide a missing deactivation or an unintended deletion.
STUB = r'''#!/bin/sh
case "${0##*/}:$*" in
    "ssh:"*" -G "*)
        printf '%s\n' "$@" >> "$HOME/ssh-lookup"
        printf 'user fixture\nhostname source.test\nport 222\n' ;;
    ssh:*)
        if [ -z "$MOCK_TRANSFER" ]; then echo refused >> "$HOME/ssh-connection"; exit 1; fi
        for arg in "$@"; do
            case "$arg" in
                "set -eu; WP_SSH_REMOTE_PATH="*)
                    printf '%s\n' "$arg" >> "$HOME/preflight"
                    if [ "$MOCK_TRANSFER" = preflight ]; then exit 6; fi ;;
            esac
        done
        case "$*" in
            *"maintenance-mode' 'activate'"*) echo activate >> "$HOME/calls" ;;
            *"maintenance-mode' 'deactivate'"*)
                echo deactivate >> "$HOME/calls"
                if [ "$MOCK_TRANSFER" = fail-cleanup ]; then exit 7; fi ;;
            *" -O exit "*) echo close >> "$HOME/calls" ;;
        esac ;;
    rsync:*)
        echo transfer >> "$HOME/calls"
        for arg in "$@"; do
            case "$arg" in --*|-az) printf '%s\n' "$arg" >> "$HOME/rsync-options" ;; esac
        done
        if [ "$MOCK_TRANSFER" != ok ]; then exit 5; fi ;;
    "ddev:wp --allow-root cli version") echo ddev-wp-check >> "$HOME/calls" ;;
    "ddev:describe -j")
        [ -z "$DDEV_FAIL" ] || exit 1
        echo '{"raw":{"type":"wordpress","primary_url":"https://demo.ddev.site"}}' ;;
    "wp-env:status --json")
        [ -z "$WPENV_FAIL" ] || exit 1
        printf '{"runtime":"docker","status":"running","installPath":"%s"}\n' "$PWD" ;;
    wp:*|wp-env:run*|ddev:wp*)
        if [ "${0##*/}" = ddev ] && [ -z "$MOCK_DDEV_WP" ]; then exit 1; fi
        # Record the operation without logging the administrator password.
        case "$*" in *" eval "*) echo admin-insert >> "$HOME/calls"; exit 1 ;; esac
        printf '%s\n' "${0##*/}" "$@" >> "$HOME/calls"
        case "$*" in
            *"user get admin --field=ID"*) printf '\377\n17\n' ;;
            *"option get wp_ssh_bridge_pseudonymized"*)
                if [ "$MOCK_TRANSFER" = pseudonyms ]; then echo 2026-01-02T03:04:05Z; fi ;;
            *"plugin list"*)
                echo '[{"name":"custom","status":"active-network"},{"name":"worker","status":"active"},{"name":"ordinary","status":"active"}]' ;;
            *) exit 0 ;;
        esac ;;
    *) exit 1 ;;
esac
'''


def run(binary, project, case):
    project.mkdir()
    for name, contents in case.files.items():
        path = project / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(contents if isinstance(contents, bytes) else contents.encode())
    env = {"HOME": str(project), "TMPDIR": str(project), "PATH": str(binary.parent),
           "LC_ALL": "C", **case.env}
    result = subprocess.run([binary, *shlex.split(case.command)], cwd=project, env=env,
                            input=case.stdin.encode(), capture_output=True, timeout=5)
    observed = {"exit": result.returncode, "stdout": result.stdout, "stderr": result.stderr}
    for path in project.rglob("*"):
        key = str(path.relative_to(project))
        mode = path.lstat().st_mode
        observed["mode " + key] = mode
        if stat.S_ISREG(mode):
            observed["file " + key] = path.read_bytes()
        elif path.is_symlink():
            observed["link " + key] = path.readlink()
    shutil.rmtree(project)
    return observed


def difference(a, b):
    if isinstance(a, bytes) and isinstance(b, bytes):
        index = next((i for i, (x, y) in enumerate(zip(a, b)) if x != y), min(len(a), len(b)))
        context = slice(max(0, index - 30), index + 100)
        return f"byte {index}: {a[context]!r} -> {b[context]!r}"
    return f"{repr(a)[:150]} -> {repr(b)[:150]}"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path, nargs="?")
    parser.add_argument("candidate", type=Path)
    args = parser.parse_args()
    failures = 0
    with tempfile.TemporaryDirectory(prefix="wpsb-compare-") as tmp:
        root = Path(tmp).resolve()
        checks = list(cases(root / "project"))
        for name in ("ssh", "rsync", "ddev", "wp-env", "wp"):
            (root / name).write_text(STUB, encoding="utf-8")
            (root / name).chmod(0o755)
        # Generated files include the absolute path of the executable.
        binary = root / "wp-ssh-bridge"
        if args.baseline:
            shutil.copy(args.baseline, binary)
            expected = [run(binary, root / "project", case) for case in checks]
        shutil.copy(args.candidate, root / "candidate")
        (root / "candidate").replace(binary)
        for i, case in enumerate(checks, start=1):
            after = run(binary, root / "project", case)
            before = expected[i - 1] if args.baseline else {"exit": case.exit_code}
            if case.command == "plugins list --json":
                rows = json.loads(after["stdout"])
                assert [(r["name"], r["status"], r["action"]) for r in rows] == [
                    ("custom", "active-network", "unblock"), ("ordinary", "active", "block"),
                    ("worker", "active", "")], rows
                assert b"delete" not in after["file calls"] and b"deactivate" not in after["file calls"]
            if case.command == "config show":
                assert b"fixture" not in after["stdout"]
            if case.command == "plugins blocked":
                assert b"updraftplus" in after["stdout"].splitlines()
            if after["exit"] == case.exit_code and (not args.baseline or before == after):
                continue
            failures += 1
            print(f"Case {i}: {case.command!r}")
            if after["exit"] != case.exit_code:
                print(f"  Expected exit {case.exit_code}, got {after['exit']}: {after['stderr'][:300]!r}")
            if not args.baseline:
                continue
            for key in sorted(before.keys() | after.keys()):
                if before.get(key) != after.get(key):
                    print(f"  {key}: {difference(before.get(key), after.get(key))}")
    print(f"{len(checks) - failures}/{len(checks)} CLI cases matched")
    return int(bool(failures))


if __name__ == "__main__":
    raise SystemExit(main())
