# Changelog

All notable changes to `wp-ssh-bridge` are documented in this file.

## [0.11.2] - 2027-01-01

### Changed

- The CLI now builds with Blood 0.0.30, which makes the Linux binary about 4% smaller.

## [0.11.1] - 2026-12-30

### Changed

- The CLI now builds with Blood 0.0.28.
- Titles on placeholder images are drawn from the original font instead of a built-in bitmap, which makes the binary about 5% smaller.

### Fixed

- Pseudonymization now finds a known name in free text when its accents are stored in the other Unicode form, as text written on macOS often has them. Before, `José Real` in a post stayed readable if the `é` consisted of an `e` and a combining accent while the customer record used a single character.
- Names in scripts added to Unicode since version 15 are recognized too.

## [0.11.0] - 2026-12-29

### Added

- Inspect the configuration schema and redacted project settings with `config schema` and `config show`. Edit a setting with `config set` or `config unset`. See [Configuration](https://wp-ssh-bridge.citation.media/docs/configuration#inspect-and-edit-project-settings).
- See installed plugins, WordPress status and available actions with `plugins list` or `plugins list --json`. Use `plugins blocked` for the complete block list. `plugins block` and `plugins unblock` change project rules without deleting or deactivating plugins. See [Blocked plugins](https://wp-ssh-bridge.citation.media/docs/troubleshooting/blocked-plugins).
- Preview pseudonymization on an installed development database with `pseudonymize`. After checking the target and backing it up, pass `--apply URL` to rewrite it without a pull. See [Pseudonymize](https://wp-ssh-bridge.citation.media/docs/commands/pseudonymize).
- Use `help pull` for grouped help, and `completion bash`, `completion zsh` or `completion fish` for shell completion. Direct transfers show progress and elapsed time in a terminal.
- Put stand-ins in the place of the images a pull leaves out, so layouts hold together without `--clone-images`. Each one is a link under the original name to a generated image in the right size and file type, in the site's main color with its logo, so the database stays unchanged and a large media library takes hardly any space. The site logo, the site icon, small images, SVGs, and icon fonts arrive for real. Switch it off with `--skip-placeholders`, `skip_placeholders: true`, or `WP_SSH_SKIP_PLACEHOLDERS=true`. See [Placeholder images](https://wp-ssh-bridge.citation.media/docs/commands/pull#placeholder-images).
- A push after such a pull leaves the stand-ins out and deletes no uploads on the target, not even with `--clone-images`.
- After a pseudonymized pull, log in with `admin` / `admin` in DDEV, wp-env and standalone sites with a [recognized development URL](https://wp-ssh-bridge.citation.media/docs/pseudonymization#log-in-after-a-pull). On multisite this account is a super admin. Choose another account with `local_admin`, `--local-admin`, or `WP_SSH_LOCAL_ADMIN`, or disable it with `none`. A clone and a pull of real data never create it. A push locks its password.
- Rebuild the generated CSS of more page builders after a `pull`, `clone`, or `push`: Automatic.css 4, Breakdance, Oxygen 6, and Spectra through their WP-CLI commands, and Divi by emptying `wp-content/et-cache/`, which Divi fills again on the next visit. Elementor, Bricks, and Beaver Builder were covered before. `--skip-cache-rebuild` turns all of them off. See [Page builder CSS](https://wp-ssh-bridge.citation.media/docs/commands/clone#page-builder-css).

### Changed

- The CLI now builds with Blood on Linux and macOS for both Intel and ARM64. The npm package and install script still select the binary for your machine.
- `push`, `pull`, and `clone` check how WP-CLI starts on a remote host once per run instead of before every remote command, and a push asks once whether the target is a multisite. This saves the most on hosts where PHP starts slowly.
- A direct `pull` and a `clone` now replace the site URLs in the database export before the import. WP-CLI's search-replace wrote every changed row back on its own, which took most of a pull: a clone with 15,000 posts and 300,000 meta rows went from 46 to 13 seconds. Unique columns still go through WP-CLI after the import, and so does the whole database when the export cannot be read. A native `ddev pull` and a push work as before.
- In both, each URL is replaced once, so a local host that contains the production host, as in `example.com.ddev.site`, needs no domain mapping to come out right. URLs inside serialized objects of plugin classes change too.

### Fixed

- A direct `push` now keeps the target in maintenance mode until its URLs are replaced. The file sync removed the target's `.maintenance` file, so visitors could reach the site while its database still held the local URLs, and the run ended with `Could not disable remote maintenance mode`.
- A file `push` no longer deletes the target's images when your local copy was pulled without them, which is the default. New local uploads are still sent. With `clone_images: true` or `push --clone-images`, a push mirrors `wp-content/uploads` as before and deletes what is missing locally.

### Upgrading

- Standalone now also creates `admin` / `admin` when `local_url` points to `localhost`, `127.0.0.1`, `[::1]`, `*.local`, `*.test`, or `*.ddev.site`. On shared sites, set `local_admin: none` or choose private credentials before pulling. Change any existing default password before sharing a site.
- Older CLI versions stop with an unknown-key error on a config that uses `local_admin` or `skip_placeholders`. Update the CLI in every checkout, including the project-local binary DDEV calls, before committing such a config.
- A pull without uploads now creates symbolic links and `wp-content/uploads/wp-ssh-bridge/`. If your repository tracks `wp-content/uploads`, do not commit them, or switch them off with `skip_placeholders: true`.
- Mac users need macOS 14.4 or newer. On older versions, stay on 0.10.0.
- Switch from `go install` to the [npm package, install script or Blood source build](https://wp-ssh-bridge.citation.media/docs/installation). Use `domains add` for domain mappings and `clone` for host transfers. Regenerate older DDEV providers with `wp-ssh-bridge provider install` to replace retired callbacks.

## [0.10.0] - 2026-11-05

### Added

- Replace personal data during `pull`, while the database downloads, so no file on either side ever holds production users, customers, or orders. The export streams over SSH through a filter in the CLI: the production database is only read, the source does nothing but the export, and the pull stops and keeps nothing when it cannot process something. The real data does pass through the memory of the machine running the pull. Adapters cover WordPress including multisite, WooCommerce with orders in HPOS tables, in `posts` and `postmeta`, or both, and Easy Digital Downloads. One person keeps one pseudonym across all tables, and sessions, payment tokens, API keys, logs, and transients stay behind. Every other value is checked for email addresses, phone numbers, IP addresses, IBANs, card numbers, and known names, and columns and keys named like personal data get placeholders, in plugin tables as well. A pull names any table without a rule where it found something; describe those with `pseudonymize_rules`. Keep your own account with `pseudonymize_keep_user_ids`. See [Pseudonymization](https://wp-ssh-bridge.citation.media/docs/pseudonymization).
- Protect what a site needs as it is. Slugs, article numbers, attachment paths, and site settings keep their values, and `pseudonymize_keep_fields` and `pseudonymize_keep_text` add your own. Email addresses are replaced in all of them.

### Changed

- **A pull now pseudonymizes by default.** Production logins and passwords no longer work on a pulled copy; see [Log in after a pull](https://wp-ssh-bridge.citation.media/docs/pseudonymization#log-in-after-a-pull). Pull real data with `--skip-pseudonymize`, `skip_pseudonymize: true`, or `WP_SSH_SKIP_PSEUDONYMIZE=true`, and confirm it by typing `real data` at a terminal; `--yes` and `--silent` do not answer this, so a script or an agent cannot switch it off by accident. A clone is unchanged and keeps real data and every file.
- **A push stops when the local database holds pseudonyms**, because it would replace the target's real users, customers, and orders. Pull with `--skip-pseudonymize` before a push that should carry real data, or pass `--allow-pseudonymized-push` when the target's data may be overwritten. A file push keeps what a pull left out on the target instead of deleting it.
- **A DDEV pull no longer writes production credentials to disk.** The file sync leaves `wp-config.php` out, and the CLI writes only the sanitised result. Before, the file sat there with the production database password until the whole sync had finished, and stayed if it failed. Salts and constants named like secrets, such as `*_KEY`, `*_SECRET`, or `*_TOKEN`, now lose their values too, and a password holding a quote or a closing parenthesis, or a `define()` over several lines, no longer slips through. A pull also leaves out copies such as `wp-config.php.bak` and `.env`.
- A pseudonymized pull also skips `*.sql` and `*.sql.gz` files, backup directories, WooCommerce logs and protected downloads, and Gravity Forms and WPForms uploads.

### Fixed

- Recognize tables in the comma-separated output of `wp db tables --format=csv`, so multisite URL rewrites find the `site` and `blogs` tables.

## [0.9.0] - 2026-09-29

### Added

- Rebuild page builder CSS after the database transfer of `pull`, `clone`, and `push`, including DDEV's native `ddev pull`/`ddev push`. The CLI runs `wp elementor flush-css`, `wp bricks regenerate_assets`, and `wp beaver clearcache` with plugins and themes loaded, adds `--network` on multisite where supported, and skips builders whose command is not registered. A failing command is reported as a warning and never aborts the operation. Disable it with `--skip-cache-rebuild`, `skip_cache_rebuild: true`, or `WP_SSH_SKIP_CACHE_REBUILD=true`.
- Block the official Cloudflare plugin (`cloudflare`) during pulls. It holds an API token for the production zone, so a development copy could purge or reconfigure the live site's cache. It is excluded from the file sync and removed from the local site like the other blocked plugins.
- Choose which tables a pull or clone removes after the import when the imported database does not contain them, with `db_reset`, `WP_SSH_DB_RESET`, or `--db-reset`: `database` removes every such table in the database, `installation` only the tables of the installation the `wp-config.php` described, and `none` keeps them and reports how many. A pull defaults to `database` in DDEV and wp-env and to `installation` in standalone mode; a clone defaults to `installation`. A native `ddev pull` always empties the database, because DDEV imports the dump itself.
- Document how to migrate a site: running `clone` on the new server, which connects to the old one with a forwarded SSH agent, or cloning through your own machine and pushing to the new host. See [Migrate a site](https://wp-ssh-bridge.citation.media/docs/migrate-a-site).

### Changed

- A pull now switches the local `$table_prefix` to the source's prefix when they differ, for example `wp_` locally and `abc_` on the source. Before, a local `wp-config.php` kept by standalone and wp-env pulls or by `--skip-files` still pointed at the old tables, so the site showed the installer or old content. The tables keep the source prefix. A config without a `$table_prefix` line, as in Bedrock, gets a warning naming the prefix to set.
- A direct pull now removes the local tables the pulled database does not contain, after a successful import; a failed import removes nothing. The import only replaced the tables in the dump, so an old local copy lingered: plugin tables the source no longer has, and the whole previous installation after a prefix change. The next push then uploaded them along. DDEV and wp-env give each project its own database, so by default everything the dump does not recreate goes, as `ddev import-db` already did for a native `ddev pull`. A standalone project may share its database, so by default only the tables of the local installation go. `db_reset` changes this.
- Exports now cover the WordPress installation's tables only, on the source for pull and clone and locally for a direct push. `wp db export` dumped the whole database, so other sites or applications sharing it travelled along to the development machine and on to the push target. Another installation, even one whose prefix starts with the same characters, is recognised by its own `options` and `users` tables. On hosts that disable PHP functions for the export, the table lookup gets the same override as `wp db export`. When the prefix or the table list cannot be read, the whole database is exported as before.
- `clone` into a target that already runs WordPress now removes that installation's tables. The import only replaced the tables the dump contains, so the old site's other tables stayed behind, all of them when it used another prefix. The previous installation is found through the target's own `wp-config.php` and is only cleaned up when that config used the same database. Before the import, the clone stops if it would overwrite a table that belongs to anything else, such as another site sharing the database; with `db_reset: none` it also refuses a `--db-prefix` rename onto a kept table. By default the database is never reset as a whole; `db_reset: database` declares the whole target database replaceable.

### Fixed

- Rewrite the source URLs in the database on pull, in every runtime. The replacement read the old URL with `wp option get home`, which reports `WP_HOME` when the config defines it: a standalone pull writes the local URL into `wp-config.php` first, DDEV's `wp-config-ddev.php` defines it from `DDEV_PRIMARY_URL`, and wp-env's generated config always defines it. The replacement therefore rewrote the local URL to itself, and the imported `home` and `siteurl` options and every link in the content kept the production URL, which a later push carried on to the target. The site still opened locally, because the constants override the options. Pull and push now read the URL as the database stores it. Pull again to fix an existing copy.
- Rewrite URLs on a direct pull in DDEV, `wp-ssh-bridge pull` rather than `ddev pull`. The CLI read `ddev describe -j` as a bare project description, but DDEV prints a log record with the description under `raw`, so the project URL, type, and root came back empty. A direct pull without `local_url` then skipped the URL replacement with `Skipping WordPress URL replacement because … the old or new URL could not be detected`. The native `ddev pull` was not affected, because DDEV passes the URL to its hooks.

- Export the local database on every direct push. The push reused any `db.sql.gz` in the scratch directory, a shortcut meant for the dump DDEV exports right before a native `ddev push`. After a `pull --skip-import` that file was the source's database, so the next push uploaded it instead of the local site.
- Stop a push before maintenance mode and the upload when the target's `wp-config.php` uses another table prefix than the local database, with `the push target uses the table prefix …, but the local database uses …`. The push keeps the target's `wp-config.php`, so its WordPress went on reading its old tables. A target without WordPress yet skips the check.
- Stop writing one-shot values into `.wp-ssh.yaml`. A standalone or wp-env `pull`, `push`, or `clone` saved every flag and environment value into the config file, including `WP_SSH_CLONE_DB_PASSWORD` and secrets resolved by `op run` and similar tools, so they could end up in Git. A `--silent` run no longer writes the file, and an interactive run saves only the values confirmed at the prompts, never the clone database password.
- Let `plugins remove` run in a standalone project that has its `.wp-ssh.yaml`, instead of requiring `--project-root`.
- Name the receiving side the target in messages: `Skipping local maintenance mode: no installed WordPress site in the local WordPress root yet` and `… --clean-target replaces the target site`. "Destination" now only means the SSH address.
- Sanitize `wp-config.php` before the database import in a direct `pull` in DDEV mode. The file copied from the source still carried the production database constants when maintenance mode and the import ran through `ddev wp`, so the import used them: it failed, or reached the production database when that host was reachable from the container.
- `clone --db-prefix` renames the imported tables, the `user_roles` option of every site, and the user meta keys WordPress derives from the prefix. Before, only `wp-config.php` changed, so a prefix that differed from the source pointed the cloned site at missing tables.
- Stop a clone before the import when `wp-config.php` resolves to another database than the target credentials, for example because an included file defines the database constants first.
- Stop a push into a target without an installed site before anything is uploaded when no target URL is known. The target URL is read from the site the import replaces, so a first push into an empty directory found none, imported anyway, and left the local URLs in the target database. The push now asks for `push_url`, `WP_SSH_PUSH_URL`, or `--push-url` unless a push domain mapping or `--skip-search-replace` covers the URLs.
- Keep a cloned site's URLs unless a target is named. A clone fell back to a development host and wrote `WP_HOME` and `WP_SITEURL` as `https://localhost` into the target's `wp-config.php`, also with a domain mapping without a protocol, so the migrated site redirected to `localhost`. Now a clone without `local_url`, `WP_SSH_PULL_LOCAL_URL`, `--local-url`, or a pull domain mapping keeps the source URL and says so. With a target, the database is rewritten and the URL constants get the same replacements, but only where the copied `wp-config.php` already defines them, so a site that keeps its URLs in the database gets no new constants and a `WP_SITEURL` in a subdirectory keeps its path.

### Upgrading

- A pull now removes local tables the pulled database does not contain. In DDEV and wp-env that is every such table in the project database, in standalone mode every such table of the local installation. Keep local-only tables with `db_reset: none`, `WP_SSH_DB_RESET=none`, or `--db-reset none` before the next pull.
- A clone into a target that already runs WordPress removes that installation's tables the dump does not contain. Back up the target database first, or set `db_reset: none`.
- Local copies pulled with an earlier version may still hold the production URL in the database, and so may targets pushed from them. `wp db search <production-host>` finds them; pull again to rewrite a local copy.
- Older CLI versions stop with an unknown-key error on a config that uses `db_reset` or `skip_cache_rebuild`. Update the CLI in every checkout, including the project-local binary DDEV calls, before committing such a config.

## [0.8.1] - 2026-09-25

### Fixed

- Clone into an empty target. Maintenance mode needs an installed WordPress site, so a clone into an empty directory or a new database stopped with `Enabling local maintenance mode failed` before the import. The CLI now checks with `wp core is-installed` and imports without maintenance mode when no site is installed yet, and `clone --clean-target` skips it outright because the previous site is being replaced. The same check covers a fresh project's first pull and the first push into an empty target directory.

## [0.8.0] - 2026-09-25

### Added

- Share one SSH connection per login for the whole run. The first preflight check opens an OpenSSH control master, and every later check, WP-CLI command, and transfer reuses it, so an SSH agent that asks for approval, such as 1Password's, asks once per login instead of once per command. The connection closes when the command finishes, fails, or is interrupted, and a leftover one closes itself after ten idle minutes. DDEV provider steps run as separate processes and authenticate once each.

### Fixed

- Pull database exports from hosts that disable PHP's `exec()` for the command line, a common shared-hosting hardening, verified on Hostinger. WP-CLI's `wp db export` calls `exec()` directly, so on these hosts it died with exit status 255 and no message. Preflight now detects which of the functions the export needs are disabled and runs only the export with them removed from the host's `disable_functions` list, through a `php -d` startup option of that one process. Nothing on the host changes, and every other disabled function stays disabled. The check never runs code inside WP-CLI, so a `wp-cli.yml` that disables `eval` does not affect it. Preflight stops with a message naming the functions when the host blocks the override. See [Disabled PHP functions](https://wp-ssh-bridge.citation.media/docs/troubleshooting/disabled-php-functions).

## [0.7.0] - 2026-09-22

### Added

- Accept one SSH destination per target instead of separate user, host, and port values: `pull_destination` and `push_destination`, `WP_SSH_PULL_DESTINATION` and `WP_SSH_PUSH_DESTINATION`, `--destination` and `--push-destination`. A destination is `user@host[:port]`, an `ssh://` URL, or an alias from `~/.ssh/config`, and `init` prints what `ssh -G` resolves it to. An alias needs no user in the config, because `~/.ssh/config` supplies it, and it is also the way to reach an IPv6 host: macOS' built-in rsync cannot pass an IPv6 literal on, so a destination refuses one. On `push`, `--destination` aliases the push target like the other short flags.
- Keep the split `pull_user`, `pull_host`, and `pull_port` keys working. A destination and split values in the same file, environment, or command line are rejected rather than merged, so a stale `pull_user` can never override an alias. A destination from the environment or a flag replaces the split keys of the config file, so `WP_SSH_PULL_DESTINATION` works as an override on existing projects.
- Document SSH access on its own page: the address forms, how aliases resolve, what the CLI deliberately leaves to OpenSSH and your SSH agent, and what to check when a connection fails. The agents of 1Password, Bitwarden, and Proton Pass work unchanged; the CLI ships no vendor code for any of them.
- Document secrets managers: which values belong in one, and how `op run` and `pass-cli run` with a file of secret references, or `bws run` with a Secrets Manager project, inject them as `WP_SSH_*` variables for one run, locally and under DDEV.

### Changed

- Stream the database dump through `ssh` itself when rsync is unavailable, instead of a separate `scp` process. One program fewer to require, and the same options on every connection; the `--force-scp` flag and the "scp/tar" transport name are unchanged.
- Ask for one SSH destination first during interactive `init`, and only fall back to the separate user, host, and port prompts when it is left empty.

### Upgrading

- Older CLI versions stop with an unknown-key error on a config that uses `pull_destination` or `push_destination`. Update the CLI in every checkout, including the project-local binary DDEV calls, before committing such a config.

## [0.6.0] - 2026-09-17

### Added

- Block the widely used remote management plugins during pulls: ManageWP, MainWP, InfiniteWP, and WP Umbrella. They report the site to an external dashboard and accept instructions back, so a development copy shows up alongside the real ones and can be updated or backed up from there by mistake.
- Block the widely used image optimization plugins during pulls: Smush, Imagify, EWWW, ShortPixel, Optimole, TinyPNG, Robin, and reSmush.it. They optimize through a third-party service with the production account's credentials, so on a development copy they spend the client's quota on images nobody will see. Optimizers that convert locally are deliberately left alone.
- Add wp-env (`@wordpress/env`) support as a third runtime mode. The CLI detects a wp-env project from `.wp-env.json` or `.wp-env.override.json`, reads `wp-env status --json` for the local URL and install path, and runs local WP-CLI through `wp-env run cli`. Database dumps are staged inside the tree wp-env mounts at `/var/www/html` so the import runs against the container database instead of an unreachable host connection.
- Warn before a file pull when `.wp-env.json` declares `plugins`, `themes`, or `mappings`. Those bind mounts shadow the host WordPress tree, so files pulled into them never reach WordPress.

### Changed

- Rename the `migrate` command to `clone`. The target database settings move with it: the config keys `migrate_db_host`, `migrate_db_name`, `migrate_db_user`, `migrate_db_password`, and `migrate_db_prefix` become `clone_db_*`, and the `WP_SSH_MIGRATE_DB_*` environment variables become `WP_SSH_CLONE_DB_*`. The old command name, keys, and variables are no longer accepted; running `migrate` prints a hint pointing to `clone`. Update saved `.wp-ssh.yaml` files and automation.
- Preserve the local `wp-config.php` during pulls in wp-env mode, as in standalone mode. wp-env generates it with working local database credentials and rewrites it on every start, so its URL constants are left untouched.
- Reject `migrate` in wp-env projects, matching the existing DDEV restriction. The import would otherwise go to the container database instead of the injected target credentials.
- Resolve the project root for `plugins remove` in wp-env projects instead of failing with a DDEV-only lookup error.
- Gate runtime detection behind filesystem markers so `ddev describe` no longer runs in projects without `.ddev/config.yaml`, and route every path and WP-CLI helper through the mode detection resolved, so a pinned integration is honored consistently.
- Reject `push` in wp-env projects. The local WordPress tree is wp-env-managed and its mounted plugin, theme, and upload directories are empty on the host, so `rsync --delete` would erase them on the target.
- Require `.wp-env.json` or `.wp-env.override.json` to enter wp-env mode. A project-local `node_modules/.bin/wp-env` is present in any repo listing `@wordpress/env` as a dev dependency and no longer flips the runtime.
- Resolve the wp-env WordPress root from the generated `docker-compose.yml` so a `core` entry in `.wp-env.json` is honored instead of assuming `<installPath>/WordPress`.
- Fail instead of falling back to standalone mode when a wp-env project's environment cannot be probed, which previously pointed the local WordPress root at the repository itself.
- Skip blocked-plugin cleanup when `.wp-env.json` declares mounts, since `wp plugin delete` runs inside the container where those mounts are the user's source tree.
- Remove the staged database dump after a successful import and write a deny-all `.htaccess` beside it; in wp-env mode the scratch directory is inside the tree served over HTTP.
- Stop persisting a one-shot `--integration` flag or `WP_SSH_INTEGRATION` value into the project config file. Only `init --integration` writes it.
- Limit the `integration` pin lookup to the project that owns a config file, so an unrelated ancestor `.wp-ssh.yaml` no longer pins nested projects.
- Prompt for missing pull/push values in every non-DDEV mode, not only standalone.
- Exclude wp-env bind-mounted plugin, theme, and mapping paths from file pulls, derived from the generated `docker-compose.yml`. Pulled files there would be shadowed by the mounts, and `rsync --delete` against a live mountpoint can fail.
- Stop wp-env detection at the first directory that is a project of its own, so an ancestor `.wp-env.json` cannot hijack a nested DDEV or standalone project.
- Resolve wp-env status from subdirectories and explicit `--project-root` values by walking up to the project root, and bound the `wp-env status --json` probe with a timeout.
- Register `--integration` on `plugins remove` and `domains` as well, and name the DDEV alternative in the wp-env-unreachable error when the repository also carries a DDEV config.
- Add an `integration` config key, `--integration` flag, and `WP_SSH_INTEGRATION` environment variable to pin the runtime to `ddev`, `wp-env`, or `standalone`. A pin is strict and fails rather than falling back to standalone mode, which would sync into a different local WordPress root.

## [0.5.0] - 2026-07-12

### Added

- Add `migrate --clean-target` to remove pre-existing target content before syncing. The rsync transport uses `--delete`; the scp/tar transport empties the resolved WordPress directory while preserving operational files and refusing unsafe filesystem-root or home-directory targets.

### Changed

- Make migrations additive by default on both rsync and scp/tar transports. Normal non-migration pulls continue to mirror the source with rsync `--delete`.
- Use DDEV's resolved `DDEV_TLD` when deriving `additional_hostnames`, allowing custom project TLDs as well as `ddev.site`.

### Fixed

- Prevent protocol-less multisite domain mappings from rewriting a newly generated local hostname a second time. A mapping such as `acme-group.de` to `acme-group.de.ddev.site` now updates bare domains and complete URLs exactly once ([#7]).

[0.11.2]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.11.1...v0.11.2
[0.11.1]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.11.0...v0.11.1
[0.11.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.5.3...v0.6.0
[0.5.0]: https://github.com/Citation-Media/wp-ssh-bridge/compare/v0.4.1...v0.5.0
[#7]: https://github.com/Citation-Media/wp-ssh-bridge/issues/7
