# Agent Instructions

This repository maintains `wp-ssh-bridge`, a Go CLI for pulling and pushing WordPress databases and files over SSH, with DDEV provider integration.

It is a monorepo with two parts:

| Part | Location | What it is |
| --- | --- | --- |
| Application | `cmd/`, `internal/`, `go.mod` at the repository root | The Go CLI. It stays at the root because that is what its module path and `go install` resolve to. |
| Documentation | `packages/documentation` | The Blume site that renders the MDX pages. An npm workspace. |
| npm wrapper | `packages/npm` | The `@citation-media/wp-ssh-bridge` npm package. Ships no binary; downloads the release matching its own version. Its `bin` stays `wp-ssh-bridge`, so commands are unaffected by the scope. |
| Documentation content | `docs/` | The MDX pages themselves, deliberately outside the site package. |
| End-to-end environment | `e2e/` | Docker hosts reached over real SSH, plus local DDEV and wp-env projects. See `e2e/README.md`. |

Writing documentation means editing `docs/`. Only changes to the site itself, its theme, the landing page, or `install.sh` touch `packages/documentation`.

## Keep The Agent Skill Current

Other agents may only see the CLI and the project skill, not `README.md`. When changing user-facing behavior, commands, troubleshooting guidance, configuration keys, environment variables, or DDEV workflows, update the skill in `skills/wp-ssh-bridge-cli/` in the same change.

Keep the skill concise. It should contain only knowledge agents need to correctly operate or troubleshoot the CLI:

- Current commands and flags agents should recommend.
- Important configuration keys and environment variables.
- DDEV-specific workflow rules and common failure fixes.
- Safety guidance for destructive operations such as push.
- Small verification steps users can run after pull or push.

Do not copy broad README narrative, release marketing, internal implementation details, or obsolete migration history into the skill.

The skill lives in `skills/wp-ssh-bridge-cli/`, the agentskills.io layout, and reaches users three ways at once:

- **As an APM package.** `apm.yml` at the repository root makes the repo installable with `apm install Citation-Media/wp-ssh-bridge`. Its `marketplace:` block is the source for the catalogue served at `/marketplace.json`; regenerate that file with `npm run skill:pack` after a version bump, which runs `apm pack` and copies the result into `packages/documentation/public/`. The release workflow does not touch `apm.yml`, and `apm pack` reads the `version` from the tagged commit's copy, so set it in the release pull request, before tagging. Tag releases with a lightweight tag (`git tag vX.Y.Z <commit>`): `apm pack` records the SHA the tag points to, which for an annotated tag is the tag object instead of the release commit, so check the `sha` in the regenerated file.
- **From the documentation site.** `ai.skills` in `packages/documentation/blume.config.ts` points at `skills/`, so every build bundles the directory into `/.well-known/agent-skills/` with a discovery index. `npx skills add https://wp-ssh-bridge.citation.media` reads that index, so the skill installs from the site without touching Git.
- **As a plain archive**, unpacked by hand from the same URL.

Editing the skill therefore ships it on the next docs deploy. A `SKILL.md` with an invalid `name` or `description` is skipped with a build warning instead of published. Keep the layout as `skills/<name>/SKILL.md`: both APM and `npx skills` recognize it, and moving it would break all three routes.

When changing the embedded default blocked-plugin list, update the list and its tests. Do not mirror specific default plugin slugs into the skill unless agents need to mention them to operate or troubleshoot the CLI.

The documentation does list every slug, on `docs/troubleshooting/blocked-plugins.mdx`, because users need to know which plugins vanish from their site. `TestDocumentationListsEveryBlockedPlugin` compares that page against `defaultPluginList` in both directions and checks the count in the prose, so the page cannot drift; adding a plugin without documenting it fails the suite. The page collects slugs from its bare ```text blocks, so give any other example block a title.

## Support Both Transports: rsync And scp

Everything that moves files or database dumps must work over rsync and over the scp transport. Hosts without rsync are common, and there the CLI falls back on its own; `--force-scp` selects the same path by hand. A change that only works with rsync is not finished.

"scp" is the historical name of the fallback, which appears in messages as `scp/tar`. It runs no `scp` process: files travel as a tar stream over SSH, and dumps stream through `ssh` itself. `needsScpTransport` in `internal/app/scp.go` picks the transport.

- Change both paths together: `filesPull` with `filesPullTar`, `filesPush` with `filesPushTar`, and both branches of the database transfer.
- Put exclusions in the shared lists, `buildRsyncExcludes` and `buildPushRsyncExcludes`, which `buildTarExcludeArgs` translates for tar. A raw rsync `--filter` rule has no effect on tar, so give it an explicit counterpart there.
- Never make rsync a hard requirement, neither in the preflight checks nor in a new step.
- Where tar cannot do the same, as with `--delete`, keep the result safe, print a warning, and document the difference in `docs/how-it-works.mdx` and the skill.
- Test both: unit tests for each path, and end-to-end scenarios with rsync as well as with `--force-scp` or the `wpsb-legacy` host, which has no rsync.

## Pseudonymization Adapters

`pull` streams the export over SSH through the filter in `internal/app/pseudonymize_filter.go`, driven by the declarative rules in `internal/app/pseudonymize_adapters.go`. `pseudonymize_scan.go` finds personal data by its shape and `pseudonymize_structured.go` by its key, inside serialized and JSON data. To support another plugin, add an adapter there, checked against the plugin's real schema, and plant its data in `e2e/host/fixtures/shop-data.php`, so `expect_source_holds` and `expect_no_leaks` prove the rule works. Update the coverage table in `docs/pseudonymization.mdx`. Values the site needs as they are, such as an article number, belong in the adapter's `Protect` or a meta rule's `ProtectKeys`; these never spare email addresses.

The real data passes through this process, so an error message must never quote a value, and nothing but the finished result may reach a file. Changes to the filter need `go test -race ./internal/app -run 'TestFilter'` and the `pseudonymize-*` scenarios.

## Keep The Documentation Site Current

`docs/` holds the public documentation, published at https://wp-ssh-bridge.citation.media. When changing user-facing behavior, update the page that covers it in the same change:

- `docs/commands/{pull,push,clone}.mdx` for command behavior and flags, including the per-runtime tabs.
- `docs/configuration.mdx` for config keys, environment variables, and flags.
- `docs/how-it-works.mdx` for the pipeline, runtime detection, and safety rules.
- `docs/troubleshooting/` for new failure modes and their fixes.

Pages are MDX and may use Blume components such as `Tabs`, `Steps`, `CardGroup`, and `:::note` callouts. Write for a reader who knows WordPress but not this tool, and prefer a short explanation over a bare list of flags.

Verify documentation changes from the repository root. The changelog source reads GitHub Releases, so a token has to be present or the changelog builds empty:

```bash
export GITHUB_TOKEN="$(gh auth token)"
npm install
npm run docs:build
npm run docs:validate
```

Use `--isolated` when a dev server is running, so the build does not corrupt its runtime:

```bash
cd packages/documentation && npx blume build --isolated
```

The changelog is generated from GitHub Releases, so do not add changelog pages by hand. `CHANGELOG.md` remains the in-repository record and the source for release notes.



## Release And Deploy Pipeline

Tagging a release runs `.github/workflows/release.yml`:

1. Tests run, then binaries are built for macOS and Linux on `amd64` and `arm64` and stamped with the tag.
2. The archives and `checksums.txt` are attached to a GitHub release whose notes are the matching `CHANGELOG.md` section, extracted by `scripts/release-notes.sh`. A tag with no section falls back to generated notes. Those notes are also what the documentation site renders as its changelog, so write them for users rather than for the commit log.
3. The `npm` job derives the version from the tag, writes it into `VERSION` and the wrapper's `package.json`, commits that back to the default branch, and publishes. It runs after the release exists, because the package downloads its binary from that release. A prerelease tag such as `v0.7.0-rc.1` publishes under the `next` dist-tag, is marked as a GitHub prerelease so `releases/latest` and the install script stay on the last stable build, and skips the version write-back; install it with `npm install --save-dev @citation-media/wp-ssh-bridge@next` or `install.sh --version v0.7.0-rc.1`.

Do not bump the version by hand before tagging. The workflow owns it, and the commit it pushes afterwards is also what makes Cloudflare rebuild the site with the new release in its changelog.

Each archive is attached twice, under its versioned name and under a version-free one, so `releases/latest/download/<name>` is a permanent link to the newest build. `checksums.txt` lists both names for the same digest, which lets `shasum -c --ignore-missing` verify whichever file was fetched.

`packages/documentation/public/install.sh` relies on that: the default install is a plain download from the permanent link with no version to resolve, and `--version` addresses the tag directly. Renaming the release artifacts means changing that script and the download table in `docs/installation.mdx` too.

The changelog is generated from GitHub Releases by the `github-releases` content source, authenticated with `GITHUB_TOKEN`. Release notes are what users read, so write them well.

The site is deployed to Cloudflare Workers as `wp-ssh-bridge-docs`, at https://wp-ssh-bridge.citation.media. Server output is required because the site hosts an MCP server at `/mcp`; every other route is prerendered.

### The First npm Publish

Trusted publishing creates the package on its first successful run, so no manual publish is needed. Register the trusted publisher at npmjs.com before the first tag, otherwise the job fails with an authentication error and you simply re-run it once the setting is in place.

Publishing by hand still works when you need it, from `packages/npm`:

```bash
npm publish --dry-run
npm publish --access public
```

`prepublishOnly` runs either way: `scripts/check-release.js` sends a HEAD request for all four archives and `checksums.txt` at the tag `v<version>` and refuses to publish when any is unreachable, because a version whose release cannot serve the binary breaks every install of it. Override it with `WP_SSH_BRIDGE_SKIP_RELEASE_CHECK=1` only when you are about to create that release.

### Infrastructure The Pipeline Expects

Cloudflare hosts only the documentation site, as the `wp-ssh-bridge-docs` Worker. Binaries need no infrastructure of their own; GitHub serves them.

The custom domain is a Worker-level trigger, attached once and independent of the generated Wrangler config:

```bash
wrangler deploy --config dist/server/wrangler.json --name wp-ssh-bridge-docs --domains wp-ssh-bridge.citation.media
```

Plain deploys afterwards keep it, which is what makes the automatic builds safe. Without it the hostname falls through to the zone's wildcard record and answers with an unrelated nginx page rather than 404, so a broken attachment looks like a stale site rather than an error.

Deployment runs through Cloudflare Workers Builds, connected to this repository. Its build settings must be:

| Setting | Value |
| --- | --- |
| Root directory | `packages/documentation` |
| Build command | `npm run build` |
| Deploy command | `npm run deploy` |
| Version command (runs for non-production branches) | `npm run deploy:preview` |
| Environment variable | `GITHUB_TOKEN`, so the changelog source is not throttled by GitHub's anonymous rate limit |

The deploy commands matter: plain `npx wrangler deploy` cannot find the adapter's config at `dist/server/wrangler.json` and fails with "Could not detect a directory containing static files", and the default "Version command", `npx wrangler versions upload`, which Workers Builds runs for every branch other than `main`, fails the same way with "Missing entry-point to Worker script". Both scripts pass that config and pin the Worker name. `deploy:preview` uploads a version without deploying it, so a pull request branch gets a preview URL and production traffic is untouched.

Nothing in GitHub Actions deploys the site. Workers Builds owns it end to end.

One consequence is worth knowing: the changelog is built from GitHub Releases, and publishing a release creates no commit, so the site keeps the previous changelog until the next push. Pushing the version bump for the release after the tag, rather than before, is enough to close that gap; a manual rebuild in the Cloudflare dashboard also works.

GitHub repository settings:

GitHub needs no secrets at all. Cloudflare Workers Builds authenticates on its own side, and npm publishing uses trusted publishing, where the job proves its identity with a short-lived OIDC token rather than a stored one.

Configure that once at npmjs.com on `@citation-media/wp-ssh-bridge`, under Trusted Publishers:

| Field | Value |
| --- | --- |
| Organization | `Citation-Media` |
| Repository | `wp-ssh-bridge` |
| Workflow filename | `release.yml` |
| Environment | leave empty |

Trusted publishing requires npm 11.5.1 and Node 22.14 or newer, which is why the job pins Node 24. npm attaches provenance by itself, so the workflow passes no `--provenance` flag.

The npm package is scoped to `@citation-media`, so the organization owns it from the first publish and membership controls who can release it. The scope requires `--access public`, which the job passes and `publishConfig` also records. The job requests `id-token: write`, and npm attaches provenance because the repository is public.

## The Dependency Pins In The Root Manifest

The workspace root declares `astro` and `js-yaml` as dependencies and overrides `astro`. None of that is arbitrary; removing it reintroduces two concrete failures.

`@scalar/astro`, which blume pulls in for its API-reference feature, still peers on `astro <= 6`. Without the override npm hoists a vulnerable astro 6 into the root, the Cloudflare adapter binds to it and npm marks it invalid, while blume quietly builds against its own nested astro 7. The override collapses that to one astro and removes a critical advisory.

Pinning `astro` at the root then moves its js-yaml 4 into the hoisted position, and blume needs js-yaml 5 there. The build fails with `The requested module 'js-yaml' does not provide an export named 'binaryTag'`. Declaring `js-yaml` at the root restores it; the packages that genuinely need js-yaml 3 or 4 keep nested copies.

After changing any of this, run a real build. Neither failure shows up in `npm install`.

## Development

- Match the existing Go style and keep changes focused.
- Run `gofmt` on modified Go files.
- Run `go test ./...` before finishing code changes. If the sandbox blocks the default Go cache, use a writable cache such as `GOCACHE=/private/tmp/wp-ssh-bridge-go-cache go test ./...`.
- Do not commit generated local project files or machine-specific paths.
- For changes to pull, push, or clone behavior, run `e2e/wpsb-e2e up` once and then `e2e/wpsb-e2e test`. The scenarios run against real SSH, WP-CLI, and MariaDB in Docker and assert on the databases, which unit tests with faked binaries cannot. Add a scenario to `e2e/lib/scenarios.sh` when a change has an observable outcome there.
