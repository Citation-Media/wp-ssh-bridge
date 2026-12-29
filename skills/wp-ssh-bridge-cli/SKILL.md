---
name: wp-ssh-bridge-cli
description: Guide for installing, setting up, and using the wp-ssh-bridge CLI to pull, clone, or push WordPress databases and files over SSH. Use this whenever the user asks to install wp-ssh-bridge, set up or initialize a project for it, write its config, or run, automate, or troubleshoot wp-ssh-bridge, DDEV pull/push provider mode, standalone WordPress syncs, wp-env (@wordpress/env) local environments, clone mode for host-to-host site migrations, SSH destination and remote path options, args/env/config usage, monorepos with several sites, plugin block lists, pseudonymizing installed development databases, or safe WordPress pull, clone, and push workflows.
---

# wp-ssh-bridge CLI

Use this skill to guide users through the manual decisions around `wp-ssh-bridge`, and to set projects up on their behalf. Keep answers practical: show the exact value, config key, env var, or command the user must provide. Avoid explaining internal behavior that the CLI already handles automatically unless the user is troubleshooting that behavior.

## Local commands

- For first setup use `init --silent` with explicit values. For later edits inspect `wp-ssh-bridge config schema` (JSON Schema with `x-env`) and `config show` (saved YAML with sensitive settings hidden). Use `config set KEY VALUE` or `config unset KEY`. Pass flags before the key. A YAML sequence replaces a whole list. Keep credentials in the environment.
- `plugins list [--json]` shows installed local plugins, WordPress status, block source and available action. An empty action means a fixed block. `plugins blocked` lists all blocked slugs even without WordPress. If no file is configured, use `config set plugin_remove_file .wp-ssh-plugins.txt`. `plugins block SLUG` and `plugins unblock SLUG` only edit project entries. `plugins remove` deletes installed plugins. Built-in blocks cannot be removed.
- For an already installed copy, `wp-ssh-bridge pseudonymize` previews without SSH. Check the actual database host, name, prefix and stored `siteurl` against the intended disposable copy. The URL can match production. Review warnings and keep rules. Only after explicit authorization and a separate backup, stop writers and run `pseudonymize --apply URL` with the exact stored URL. Import can partially fail. Verify the marker, sample records and login. The command leaves files in place and refuses marked copies. Use `--local-admin none` on shared sites.

## Manual Inputs To Check

1. Use `pull` for a fresh development copy, `push` for a remote deployment, or `clone` for a migration that retains real data. For an existing development database, use the local `pseudonymize` preview above and skip SSH setup.
2. For transfers, confirm the SSH values the CLI cannot infer.
   - Pull: the SSH destination (`user@host[:port]`, an `ssh://` URL, or a `~/.ssh/config` alias) and the remote WordPress absolute path.
   - Push: the push SSH destination, remote WordPress absolute path, and preferably `push_url`.
   - Prefer one destination over separate user, host, and port values, and never mix the two forms for the same target. A destination from `WP_SSH_PULL_DESTINATION` or `--destination` overrides a config file that uses the split keys, but split values from the environment or flags over a config that uses a destination are rejected with `the destination already carries the user, host, and port`. For IPv6 hosts, recommend a `~/.ssh/config` alias; literals are refused.
3. Confirm local values only when they are not obvious from the project:
   - Local WordPress path when WordPress is not at the default project/docroot location.
   - Whether uploads/media should be cloned during pull.
   - Whether URL search-replace should be skipped.
   - Multisite/custom domain mappings, when production domains must be rewritten locally or pushed back remotely.
   - Any project-specific blocked-plugin list.
   - For `clone`, the target DB host, name, user, password, and optional table prefix.
4. Confirm which configuration mode the user wants:
   - Args mode for one-shot commands.
   - Env mode for CI, shells, or temporary overrides.
   - Config mode for versioned project defaults.
5. For push operations, explicitly verify the push destination, remote path, and URL. Push overwrites the target database and files.

Do not ask the user to choose DDEV, wp-env, or standalone mode unless they are explicitly asking about mode behavior. The CLI detects that automatically. Before giving version-specific commands, check `wp-ssh-bridge version` and `wp-ssh-bridge --help`; beyond this skill, the docs site below is the reference.

## Install Or Update wp-ssh-bridge

Pick one route per project and stay with it. In DDEV projects the generated provider files call the binary by the path of whichever route ran `init`, so switching routes later means rerunning `wp-ssh-bridge provider install`.

**npm, for projects that already have a `package.json`.** The package is versioned with the project and downloads the matching release on install:

```bash
npm install --save-dev @citation-media/wp-ssh-bridge
npx wp-ssh-bridge version
```

Every command in this skill then runs as `npx wp-ssh-bridge <command>`. Every machine that runs `ddev pull` needs `npm install` first, because the provider files point at the package's binary inside `node_modules`.

**The install script, for everything else.** It verifies the SHA-256 checksum and installs to `.ddev/bin/wp-ssh-bridge` inside a DDEV project or into the current directory otherwise. Run it from the project root:

```bash
curl -fsSL https://wp-ssh-bridge.citation.media/install.sh | sh
```

Use `--dir <path>` for another folder, `--global` for `/usr/local/bin`, and `--version <tag>` to pin a release. In a DDEV project, run the binary as `./.ddev/bin/wp-ssh-bridge`.

To fetch the GitHub release through `gh` instead, run the script bundled with this skill, relative to the skill directory. Its argument is a DDEV project root or any folder, with the same `.ddev/bin` behavior:

```bash
scripts/install-wp-ssh-bridge.sh /path/to/project
```

For source builds follow `blood/README.md` in the repository. Use the pinned Blood toolchain and `scripts/build-blood.sh`.

Full documentation, including per-command guides and troubleshooting, is at https://wp-ssh-bridge.citation.media. When this skill and the matching reference do not cover an error or option, read https://wp-ssh-bridge.citation.media/llms.txt and follow it to the page you need; every page is also served as Markdown by appending `.md` to its path. Use the MCP server at `https://wp-ssh-bridge.citation.media/mcp` instead when it is already configured. Do not go there first; the skill and references are the curated answer.

## Set Up A Project Without Prompts

Follow this when asked to set up, initialize, or configure a project, or to get a first pull working. Plain `wp-ssh-bridge init` prompts interactively and blocks an agent; `--silent` takes every value from flags, environment, and existing config instead.

1. Collect the values the CLI cannot infer before running anything: the pull SSH destination (`user@host[:port]`, or a `~/.ssh/config` alias, which then supplies user and port itself) and the remote WordPress path. Push values are optional at init and can be added later. Ask for `local_wp_path` only when WordPress is not at the project root or, in DDEV, the docroot. Do not guess SSH targets or remote paths.
2. Run init from the project root, or point at it with `--project-root`:

```bash
wp-ssh-bridge init --silent \
  --destination deploy@production.example.com \
  --remote-path /home/production/public_html
```

   Add `--local-wp-path`, `--clone-images`, and `--push-destination` with the other `--push-*` flags as needed. Ask which user IDs to keep when the developer needs their own login; `pseudonymize_keep_user_ids` goes into the config. `init --silent` validates the values, writes the config, and in DDEV mode generates the provider files. With an alias as destination it prints what `ssh -G` resolves it to; if that line names the wrong user or host, the fix is in `~/.ssh/config`, not in the CLI config.

3. Verify what was written before pulling. The files tell you which runtime the CLI detected:
   - DDEV: `.ddev/wp-ssh.yaml` plus `.ddev/providers/wp-ssh.yaml`.
   - wp-env and standalone: `.wp-ssh.yaml` at the project root.

   A DDEV project that ended up with `.wp-ssh.yaml` was treated as standalone because `ddev describe -j` failed. Rerun with `--integration ddev` to get the real error rather than a silent fallback, and start the project first if it asks for that.

4. Run the first pull. Uploads are excluded unless `--clone-images` is set or `clone_images: true` is in config:

```bash
ddev pull wp-ssh -y            # DDEV
wp-ssh-bridge pull --silent    # wp-env and standalone
```

5. Verify with the WP-CLI that matches the runtime (`ddev wp`, `npx wp-env run cli wp`, or `wp --path=<local wp path>`): `option get home`, then `search-replace <production-host> x --dry-run --all-tables-with-prefix --skip-columns=guid --report-changed-only`, which must report `0 replacements to be made`, then `plugin list`. Do not rely on `option get home` alone: it reports `WP_HOME`, which DDEV, wp-env, and a standalone pull define, so it looks local even when the content still points at production.

6. Check for `clone_db_password` and private `local_admin` credentials before committing the config. Keep paths in it relative so it works for every checkout.

For CI, the same values can come from `WP_SSH_PULL_DESTINATION` and `WP_SSH_PULL_REMOTE_PATH` instead of flags. For a monorepo with several sites, see "Several sites in one repository" in `references/general-usage.md`.

### Terminal help and completion

Use `wp-ssh-bridge help pull` or `help domains add` for grouped help in scripts. In a terminal, `-h` shows common flags and `--help` shows details. Use `provider --help-all` for DDEV callbacks and `completion bash|zsh|fish` to print a completion script. `NO_COLOR=1` disables color. Check the exit status rather than parsing terminal progress.

## Router

Read the most specific workflow reference first. Read only one reference unless the user explicitly compares workflows or the first reference says another one is needed:

| User intent | Reference |
| --- | --- |
| Cloning a site to a standalone host (site migration), `wp-ssh-bridge clone`, target DB credential injection, or host-to-host copy questions | `references/clone.md` |
| DDEV projects, generated provider files, `ddev pull`, `ddev push`, or DDEV debugging | `references/ddev.md` |
| wp-env / `@wordpress/env` projects, `.wp-env.json`, or `wp-env run cli` troubleshooting | `references/wp-env.md` |
| Standalone usage, direct CLI commands, args/env/config mode, config keys and flags, monorepos, or non-DDEV troubleshooting | `references/general-usage.md` |

## Default Recommendations

- DDEV: run `wp-ssh-bridge init` from the DDEV project root first. For interactive use recommend native `ddev pull wp-ssh -y`: DDEV imports the dump, and each provider step authenticates separately. For scripts, one-off flags, a single SSH approval per run, or maintenance mode, run the binary directly with `wp-ssh-bridge pull --silent`. The provider is `wp-ssh` unless init set another name. Push with `ddev push wp-ssh -y` or `wp-ssh-bridge push` only after the user confirms the target. Details: `references/ddev.md`.
- wp-env and standalone: `wp-ssh-bridge pull --silent`; standalone push: `wp-ssh-bridge push --silent`.
- Push overwrites the target database and files. Only a direct run in DDEV prints the resolved source or target and asks `Continue` (`--yes` or `--silent` skip it). A standalone push has no confirmation step, so check the push values in the config (or `wp-ssh-bridge domains list`) before running it.
- After a successful import, a pull removes the local tables the pulled database does not contain: by default every such table in DDEV and wp-env, only the local installation's tables in standalone mode. `db_reset` (`--db-reset`, `WP_SSH_DB_RESET`) sets `database`, `installation`, or `none` (keep and report); a native `ddev pull` always empties the database. Exports cover only the WordPress installation's tables (on the source for pull and clone, locally for a direct push, which always exports afresh); another installation with a longer prefix and its own `options` and `users` tables is left out, and without a readable prefix or table list the whole database is exported.
- A push stops before maintenance mode and the upload with `the push target uses the table prefix …, but the local database uses …` when the target's `$table_prefix` differs from the local one; set `$table_prefix` in the target's `wp-config.php` to the local prefix, or pull from that target first. A target without WordPress yet skips the check.
- A first push into an empty target stops with `the push target URL is unknown because it could not be read from the target` until `push_url`, `WP_SSH_PUSH_URL`, `--push-url`, a push domain mapping, or `--skip-search-replace` is given.
- Never recommend push in a wp-env project; the CLI rejects it, and `--integration standalone` must not be used to bypass that. wp-env must be started (`wp-env start`) with the Docker runtime before a pull. Read `references/wp-env.md`.
- Runtime detection is automatic. Recommend the `integration` config key, `--integration` flag, or `WP_SSH_INTEGRATION` only to resolve ambiguity (a repository with both DDEV and wp-env config) or to make a wrong-mode fallback fail loudly. It is not a speed optimization except for `standalone`.
- Prefer config mode for repeatable project setup, args mode for one-off overrides, and env mode for automation. Keep project-local paths in config relative so the file can be committed.
- In a monorepo, each site folder carries its own config. Use `--project-root <folder>` to drive a site from the repository root and `--config-file <name>` for a second environment of the same site, such as `.wp-ssh.staging.yaml`.
- For multisite or custom domains, recommend `wp-ssh-bridge domains add --old production.example.com --new local.ddev.site` over manual YAML edits; it writes the domain mappings for both directions. Details: `references/general-usage.md`.
- Never put private key material in config or environment variables. SSH uses normal OpenSSH behavior: loaded keys, agents (1Password, Bitwarden, and Proton Pass work as ordinary SSH agents), and `~/.ssh/config`. Bastions, proxy commands, and a pinned key (`IdentityFile <public key>` plus `IdentitiesOnly yes`, the fix for `Too many authentication failures`) belong in a `Host` block used as the destination; the CLI has no option for them. For per-developer SSH users, recommend a committed `~/.ssh/config` alias as the destination. Full guidance: https://wp-ssh-bridge.citation.media/docs/ssh-access.
- Use `WP_SSH_CLONE_DB_PASSWORD` and `WP_SSH_LOCAL_ADMIN` for private credentials. Even `init` and `domains add` keep those overrides and the environment settings for `skip_pseudonymize` and `allow_pseudonymized_push` out of the file. Pass `--local-admin` and `--skip-pseudonymize` only to pull, and `--allow-pseudonymized-push` only to push. Clone writes credentials only in the first PHP block of a `wp-config.php` starting with `<?php`. To inject values from a secrets manager, wrap the command in its run command (env mode); see "Env Mode" in `references/general-usage.md`.
- With native `ddev pull wp-ssh`, pass one-off overrides with DDEV's `--environment=WP_SSH_PULL_DESTINATION=...`; `--destination` and other CLI flags do not work after `ddev pull wp-ssh`.
- For host-to-host site migrations, recommend `wp-ssh-bridge clone` (not `pull --clone`, `push --clone`, or the former `migrate`) and read `references/clone.md` first. A clone is additive for files (`--clean-target` empties the target files first) and by default removes the previous installation's tables the dump does not contain (`db_reset`: `installation` default, `database`, or `none`).
- A pull pseudonymizes by default while the database streams in, so no file on either side holds production personal data: WordPress users and comments, WooCommerce customers and orders, and Easy Digital Downloads customers and orders arrive as `user-<ID>@example.invalid` or `guest-<hash>@example.invalid`. This is expected, not data loss. Production logins and passwords stop working. In DDEV and wp-env the pull creates an administrator `admin` / `admin` instead; `local_admin: "login:password"` (`--local-admin`, `WP_SSH_LOCAL_ADMIN`) sets another one and `none` switches it off. Standalone defaults to the same account only when `local_url` points to `localhost`, `127.0.0.1`, `[::1]`, `*.local`, `*.test`, or `*.ddev.site`. Set `local_admin: none` before a pull on shared sites. Change any existing default password before sharing. Alternatively, `wp user update 1 --user_pass=<password>` signs in as `user-1`, or `pseudonymize_keep_user_ids: "1,7"` keeps accounts as they are. `--skip-pseudonymize`, `skip_pseudonymize`, and `WP_SSH_SKIP_PSEUDONYMIZE` pull real data, but only after a person types `real data` at a terminal; `--yes` and `--silent` do not answer it, and without a terminal the pull stops with `needs a person to confirm it in a terminal`. Never try to get around this; ask the user to run that pull themselves. If a plugin breaks because a value that is not personal was replaced, add it to `pseudonymize_keep_fields` (`table.column` or `table.meta_key`, without the prefix), and a brand or hotline to `pseudonymize_keep_text`; email addresses are always replaced. Phone numbers, IP addresses, IBANs, card numbers, and known full names in any spelling are replaced everywhere outside protected values such as slugs and article numbers, and columns or keys named like personal data get placeholders such as `+00 000 0000000`. Tables named by `Personal data was replaced in tables no pseudonymization rule covers` may hold more: add them to `pseudonymize_rules`. Failures stop the pull and keep nothing. An explicit `pseudonymize` uses the same filter and checks the stored `siteurl` for the standalone login default. A clone keeps real data and every file. In DDEV, `wp-config.php` arrives sanitised: database settings removed, salts and constants named like secrets replaced with `wp-ssh-bridge-local-<NAME>`, so a local feature that needs a real key must get it from the developer. Details: https://wp-ssh-bridge.citation.media/docs/pseudonymization.
- For a pseudonymized dump, use `gzip -dc db.sql.gz` or another reader that processes every gzip member. A single-member reader can silently truncate the SQL.
- A push stops with `the local database holds pseudonyms` when the local copy came from a pseudonymizing pull, because it would replace the target's real data. Do not recommend `--allow-pseudonymized-push` unless the user confirms the target's users and orders may be overwritten; `--skip-db` pushes files only.
- A pull deliberately drops operational plugins: backup and migration tools, SMTP and mail senders, the security scanner, remote-management agents, cloud image optimizers, and the Cloudflare plugin. They are excluded from the file sync and deleted locally afterwards, and the pull output lists what it removed. This is expected, not a failure; the full list is at https://wp-ssh-bridge.citation.media/docs/troubleshooting/blocked-plugins. A project extends the list with `plugin_remove_file` pointing at a text file of one slug per line, `#` comments allowed; the built-in entries cannot be switched off.
- A direct pull and a push run in WordPress maintenance mode and lift it again even on failure; native `ddev pull` has none. `Skipping ... maintenance mode` on an empty target or with `clone --clean-target` is expected. Recommend `--skip-maintenance-mode` only when the user asks for it or WP-CLI cannot toggle it on that side. `Enabling local maintenance mode failed` with `The site you have requested is not installed` means the CLI needs updating.
- Preflight checks run before any transfer: local `ssh`, DDEV when applicable, local and remote WP-CLI when database work needs it, local path access, SSH access, the remote path, and a writable remote temp directory.
- `MariaDB client compatibility enabled` is expected on hosts that report MariaDB but only ship `mysql`/`mysqldump` (seen on Netcup/Plesk). An error about a missing `mariadb-dump` means the CLI needs updating or the host lacks `mysqldump` as well.
- Hosts that disable PHP `exec()` for the command line (verified on Hostinger) are handled automatically; preflight reports `PHP function compatibility enabled (exec allowed for WP-CLI db export only)`. A fatal error containing `does not allow re-enabling them` means the host blocks even that: ask the provider to allow the named functions for PHP CLI. `PHP function check failed ... could not determine the PHP that runs WP-CLI` means `wp cli info` fails on the host; have the user run it there. A silent exit 255 during export means the CLI needs updating. Details: https://wp-ssh-bridge.citation.media/docs/troubleshooting/disabled-php-functions.
- A direct run authenticates once per SSH login; repeated agent approval prompts within one run mean the CLI needs updating. Native DDEV provider steps authenticate once each.
- Production URLs left in the database after a pull (the dry run above finds the host) come from a CLI before 0.9.0, which skipped the rewrite whenever `WP_HOME` was defined, or from `skip_search_replace`. Update the CLI and pull again; check targets pushed from such a copy the same way.
- A pull without uploads puts stand-ins under the original names of the images it leaves out: relative symlinks into `wp-content/uploads/wp-ssh-bridge/`. The database is unchanged. The logo, site icon, SVGs, images up to 20 KB, and icon fonts arrive for real. Do not commit the links or edit an image through one. A push leaves them out and, while they exist, deletes no uploads on the target even with `--clone-images`. `--clone-images` brings the real images; `--skip-placeholders` (`skip_placeholders`, `WP_SSH_SKIP_PLACEHOLDERS`) switches the stand-ins off. If they answer `403`, the web server does not follow symlinks (Apache: `Options FollowSymLinks`).
- A file push deletes files on the target that are missing locally, but keeps its `wp-content/uploads` unless `clone_images: true` or `push --clone-images` is set. Recommend `--clone-images` on a push only when the local media is complete. Releases up to 0.10.0 delete the target's uploads after a pull without media; there, use `--skip-files` or `--force-scp`.
- A pull mirrors the source with rsync `--delete`. Log files in the WordPress tree are not copied and are removed locally; `.ddev/`, `.git/`, config files, and uploads (when not cloned) stay.
- Without rsync on either side, files fall back to tar over SSH (messages say `scp/tar`), which cannot remove stale files and warns `scp/tar transport: stale local files not removed (no --delete equivalent)`. `--force-scp` forces it. The database dump always streams over SSH.
- Do not instruct the AI to run lower-level provider callbacks, hand-written rsync commands, direct WP-CLI repair commands, or manual file edits as the normal DDEV workflow. If DDEV setup or pull fails, show the exact error, ask the user to confirm debugging, and suggest the smallest next debugging step.

## Response Shape

When answering usage questions, include:

1. The manual value being set and why the CLI cannot infer it.
2. The selected configuration mode: args, env, or config.
3. The exact command or file snippet.
4. A short safety note for destructive operations.
5. A verification command or expected successful output.

For troubleshooting, lead with the most likely cause, then show the smallest command or config change that fixes it.
