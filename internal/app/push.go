package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// dbPush uploads the local database dump and imports it on the push target with WP-CLI.
// When useSCP is true it uses scp instead of rsync for the upload step.
func (a *App) dbPush(ctx context.Context, projectRoot string, cfg Config, useSCP bool) error {
	target := cfg.pushTarget()
	if err := cfg.validatePushRequired(); err != nil {
		return err
	}

	downloadDir := downloadsDir(projectRoot)
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		return err
	}

	if cfg.PushURL == "" {
		remoteURL := a.remoteSiteURL(ctx, projectRoot, target)
		// The target URL is read from the site the import replaces. A first push into an
		// empty target has none, and continuing would leave the local URLs in the target
		// database, so stop before anything is uploaded unless something else names it.
		if remoteURL == "" && !cfg.SkipSearchReplace && len(cfg.PushDomainReplacements) == 0 {
			return errors.New("fatal: the push target URL is unknown because it could not be read from the target, which usually has no installed WordPress site yet, so the local URLs would stay in the target database. Set push_url, WP_SSH_PUSH_URL, or --push-url, add a push domain mapping, or pass --skip-search-replace to keep the local URLs")
		}
		if remoteURL != "" {
			if err := writePushURLCache(projectRoot, target, remoteURL); err != nil {
				return err
			}
		}
	} else if err := writePushURLCache(projectRoot, target, cfg.PushURL); err != nil {
		return err
	}

	localDump := filepath.Join(downloadDir, "db.sql.gz")
	if err := a.ensureLocalDBDump(ctx, projectRoot, cfg, localDump); err != nil {
		return err
	}
	if err := a.lockLocalAdminInDump(ctx, projectRoot, cfg, localDump); err != nil {
		return err
	}

	remoteTmp := trimTrailingSlash(defaultString(target.RemoteTmpDir, "/tmp"))
	projectName := firstNonEmpty(os.Getenv("DDEV_PROJECT"), filepath.Base(projectRoot), "wordpress")
	remoteDumpGZ := fmt.Sprintf("%s/ddev-%s-push-%s-%s.sql.gz", remoteTmp, projectName, time.Now().Format("20060102150405"), randomID())
	remoteDump := strings.TrimSuffix(remoteDumpGZ, ".gz")
	mariaDBSetup, mariaDBCleanup := remoteMariaDBCompatibilityCommands(remoteTmp, strings.TrimSuffix(filepath.Base(remoteDump), ".sql"), a.needsRemoteMariaDBCompatibility(target))
	remoteDumpCleanupNeeded := true
	defer func() {
		if !remoteDumpCleanupNeeded {
			return
		}
		if err := a.removeRemoteDatabaseDump(context.Background(), projectRoot, target, remoteDump, remoteDumpGZ); err != nil {
			a.UI.Warning("Could not remove push target database transfer files: %s", err)
		}
	}()

	if useSCP {
		if err := a.runStep("Uploading database export to push target", "Database export uploaded to push target", func() error {
			return a.uploadOverSSH(ctx, projectRoot, target, localDump, remoteDumpGZ)
		}); err != nil {
			return err
		}
	} else {
		args := append(rsyncArchiveArgs(), "-e", a.sshCommandString(target), localDump, sshTarget(target)+":"+remoteDumpGZ)
		if err := a.runStep("Uploading database export to push target", "Database export uploaded to push target", func() error {
			return a.runExternal(ctx, projectRoot, "rsync", args...)
		}); err != nil {
			return err
		}
	}

	remoteCommand := strings.Join([]string{
		"set -eu;",
		fmt.Sprintf("cleanup() { rm -f %s %s || true; %s; };", shellQuote(remoteDump), shellQuote(remoteDumpGZ), mariaDBCleanup),
		"trap cleanup INT TERM HUP EXIT;",
		"cd " + shellQuote(trimTrailingSlash(target.RemotePath)) + ";",
		a.remoteWPCLIPrelude(target),
		mariaDBSetup,
		fmt.Sprintf("gzip -dc %s > %s;", shellQuote(remoteDumpGZ), shellQuote(remoteDump)),
		fmt.Sprintf("wp_ssh_wp --allow-root db import %s;", shellQuote(remoteDump)),
		mariaDBCleanup + ";",
		"trap - EXIT;",
		fmt.Sprintf("rm -f %s %s", shellQuote(remoteDump), shellQuote(remoteDumpGZ)),
	}, " ")
	if err := a.runStep("Importing database on push target", "Push target database imported", func() error {
		return a.runSSHWithFilteredWarnings(ctx, projectRoot, target, remoteCommand)
	}); err != nil {
		return err
	}
	remoteDumpCleanupNeeded = false
	return nil
}

// filesPush syncs the complete local WordPress app to the push target.
// When useSCP is true it uses a tar pipe over SSH instead of rsync.
func (a *App) filesPush(ctx context.Context, projectRoot string, cfg Config, useSCP bool) error {
	if useSCP {
		return a.filesPushTar(ctx, projectRoot, cfg)
	}

	target := cfg.pushTarget()
	if err := cfg.validatePushRequired(); err != nil {
		return err
	}

	source := localWPRoot(projectRoot, cfg)
	if _, err := os.Stat(source); err != nil {
		return err
	}

	if err := a.runSSHQuietSuccess(ctx, projectRoot, target, "mkdir -p "+shellQuote(trimTrailingSlash(target.RemotePath))); err != nil {
		return err
	}

	placeholders := placeholdersExist(source)
	args := append(rsyncArchiveArgs(), "--delete", "--safe-links")
	if placeholders {
		if cfg.CloneImages {
			a.UI.Warning("Placeholders stand in for images this copy does not have, so nothing is deleted from the target's uploads. Pull with --clone-images first to mirror them.")
		}
		// Leaving the directory out also keeps the target's images from being deleted.
		args = append(args, "--exclude=/"+uploadsDirectory+"/")
	}
	for _, exclude := range buildPushRsyncExcludes() {
		args = append(args, "--exclude="+exclude)
	}
	for _, rule := range filesPullLeavesOut(cfg) {
		args = append(args, "--filter=P "+rule)
		// A rule for a directory only covers the directory, and its files are at risk as soon
		// as the local copy has that directory too.
		if strings.HasSuffix(rule, "/") {
			args = append(args, "--filter=P "+rule+"**")
		}
	}
	transfer := []string{"-e", a.sshCommandString(target), source + "/", sshTarget(target) + ":" + trimTrailingSlash(target.RemotePath) + "/"}
	if err := a.runStep("Syncing WordPress files to push target", "Push target files synced", func() error {
		return a.runExternal(ctx, projectRoot, "rsync", append(args, transfer...)...)
	}); err != nil || !placeholders {
		return err
	}
	return a.pushRealUploads(projectRoot, source, func(list string) error {
		args := append(rsyncArchiveArgs(), "--safe-links", "--from0", "--files-from="+list)
		return a.runExternal(ctx, projectRoot, "rsync", append(args, transfer...)...)
	})
}

// pushRealUploads sends the uploads of a copy in which placeholders stand in for the
// images the pull left out. Only files that exist here are sent, and nothing is deleted:
// the target has images this copy knows by name only. send gets the path of a list of files
// relative to the WordPress root, separated by null bytes.
func (a *App) pushRealUploads(projectRoot string, wpRoot string, send func(list string) error) error {
	files, err := realUploads(wpRoot)
	if err != nil || len(files) == 0 {
		return err
	}
	directory := downloadsDir(projectRoot)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	list := filepath.Join(directory, "uploads.list")
	if err := os.WriteFile(list, []byte(strings.Join(files, "\x00")+"\x00"), 0o600); err != nil {
		return err
	}
	defer os.Remove(list)
	return a.runStep("Syncing uploads without placeholder images", "Uploads synced without placeholder images", func() error {
		return send(list)
	})
}

// filesPushTar syncs the local WordPress tree to the push target using a tar pipe over SSH.
// Unlike rsync, this does not delete remote files absent locally; it only adds or updates.
func (a *App) filesPushTar(ctx context.Context, projectRoot string, cfg Config) error {
	target := cfg.pushTarget()
	if err := cfg.validatePushRequired(); err != nil {
		return err
	}

	source := localWPRoot(projectRoot, cfg)
	if _, err := os.Stat(source); err != nil {
		return err
	}

	if err := a.runSSHQuietSuccess(ctx, projectRoot, target, "mkdir -p "+shellQuote(trimTrailingSlash(target.RemotePath))); err != nil {
		return err
	}

	placeholders := placeholdersExist(source)
	localTarArgs := []string{"-czf", "-"}
	if placeholders {
		localTarArgs = append(localTarArgs, "--exclude=./"+uploadsDirectory)
	}
	for _, p := range buildTarExcludeArgs(buildPushRsyncExcludes()) {
		localTarArgs = append(localTarArgs, p)
	}
	localTarArgs = append(localTarArgs, "-C", source, ".")

	remoteCmd := "tar -xzf - -C " + shellQuote(trimTrailingSlash(target.RemotePath))

	a.UI.Warning("scp/tar transport: stale remote files not removed (no --delete equivalent)")
	if err := a.runStep("Syncing WordPress files to push target", "Push target files synced", func() error {
		return a.tarPipeToRemote(ctx, projectRoot, target, localTarArgs, remoteCmd)
	}); err != nil || !placeholders {
		return err
	}
	return a.pushRealUploads(projectRoot, source, func(list string) error {
		return a.tarPipeToRemote(ctx, projectRoot, target, []string{"-czf", "-", "-C", source, "--null", "-T", list}, remoteCmd)
	})
}

// postPush performs remote URL replacement after DDEV finishes db/files push.
func (a *App) postPush(ctx context.Context, projectRoot string, cfg Config) error {
	if cfg.SkipSearchReplace {
		return nil
	}
	target := cfg.pushTarget()
	if err := cfg.validatePushRequired(); err != nil {
		return err
	}

	pairs := []replacementPair{}
	for _, configured := range cfg.PushDomainReplacements {
		pairs = append(pairs, replacementPairsForConfiguredDomain(configured)...)
	}

	oldURL := firstNonEmpty(a.storedSiteURL(ctx, projectRoot, cfg), localSiteURL(projectRoot, cfg))
	newURL := firstNonEmpty(cfg.PushURL, readPushURLCache(projectRoot, target))
	if oldURL != "" && newURL != "" {
		autoPairs := replacementPairsForURLs(oldURL, newURL)
		if len(autoPairs) == 0 {
			a.UI.Warning("Skipping automatic push URL replacement because the local or push target URL is invalid.")
		}
		pairs = append(pairs, autoPairs...)
	}
	if len(pairs) == 0 {
		a.UI.Warning("Skipping push URL replacement because no configured push replacement pairs exist and the local or push target URL could not be detected. Set push_url or WP_SSH_PUSH_URL.")
		return nil
	}

	// Provider post-push runs in its own process without preflight, so it opens the
	// shared connection for its remote search-replace commands here.
	if err := a.openSSHSession(ctx, projectRoot, target); err != nil {
		return fmt.Errorf("push target SSH connection failed: %w", err)
	}
	// Without preflight this process does not know yet how WP-CLI starts on the target. A
	// failure is left to the first command that needs it, which probes again.
	if a.remoteWPCLIModes[remoteTargetKey(target)] == "" {
		_ = a.detectRemoteWPCLI(ctx, projectRoot, target)
	}
	unique := uniqueReplacementPairs(pairs)
	multisite := len(unique) > 0 && a.remoteIsMultisite(ctx, projectRoot, target)
	for _, pair := range unique {
		if err := a.runRemoteSearchReplace(ctx, projectRoot, target, pair.old, pair.new); err != nil {
			return err
		}
		if !multisite {
			continue
		}
		if err := a.replaceRemoteMultisiteDomains(ctx, projectRoot, target, pair.old, pair.new); err != nil {
			return err
		}
	}
	return nil
}

// ensureLocalDBDump creates the gzipped dump used by push when absent.
func (a *App) ensureLocalDBDump(ctx context.Context, projectRoot string, cfg Config, dumpPath string) error {
	if _, err := os.Stat(dumpPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(dumpPath), 0o755); err != nil {
		return err
	}

	file, err := os.Create(dumpPath)
	if err != nil {
		return err
	}

	gzipWriter := gzip.NewWriter(file)

	exportArgs := []string{"db", "export", "-", "--add-drop-table"}
	if tables := a.localInstallationTables(ctx, projectRoot, cfg); len(tables) > 0 {
		exportArgs = append(exportArgs, "--tables="+strings.Join(tables, ","))
	}
	name, args := localWPCommand(projectRoot, cfg, exportArgs...)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = projectRoot
	cmd.Stdout = gzipWriter
	stderr := bytes.Buffer{}
	cmd.Stderr = &stderr
	runErr := a.runStep("Exporting local database", "Local database exported", func() error {
		return cmd.Run()
	})
	closeErr := gzipWriter.Close()
	fileErr := file.Close()
	if runErr != nil {
		a.writeCapturedOutput(commandLabel(name), stderr.String(), true)
		_ = os.Remove(dumpPath)
		return runErr
	}
	if closeErr != nil {
		_ = os.Remove(dumpPath)
		return closeErr
	}
	if fileErr != nil {
		_ = os.Remove(dumpPath)
		return fileErr
	}
	return nil
}

// buildPushRsyncExcludes protects environment-specific config while pushing the full app.
func buildPushRsyncExcludes() []string {
	return []string{
		".git/",
		".ddev/",
		".wp-ssh/",
		// WordPress keeps maintenance mode in this file. Mirroring it away would open the
		// target to visitors while its database still holds the local URLs.
		maintenanceFile,
		"wp-config.php",
		"wp-config-ddev.php",
	}
}

// filesPullLeavesOut names what a local copy lacks because a pull never brought it. A mirror
// must not read that as deleted and remove it from the target. The rules only guard against
// deletion, so such a file that does exist locally is still sent.
func filesPullLeavesOut(cfg Config) []string {
	rules := append(wpConfigCopies(), pseudonymizedFileExcludes()...)
	if !cfg.CloneImages {
		rules = append(rules, "wp-content/uploads/")
	}
	return rules
}

// remoteSiteURL detects the current target URL before a database import overwrites it.
func (a *App) remoteSiteURL(ctx context.Context, projectRoot string, target RemoteTarget) string {
	url := strings.TrimSpace(a.remoteWPOutput(ctx, projectRoot, target, "option", "get", "home"))
	if url != "" {
		return trimTrailingSlash(url)
	}
	url = strings.TrimSpace(a.remoteWPOutput(ctx, projectRoot, target, "option", "get", "siteurl"))
	return trimTrailingSlash(url)
}

// runRemoteSearchReplace delegates serialized URL changes to WP-CLI on the target.
func (a *App) runRemoteSearchReplace(ctx context.Context, projectRoot string, target RemoteTarget, oldValue string, newValue string) error {
	if oldValue == "" || newValue == "" || oldValue == newValue {
		return nil
	}
	title := fmt.Sprintf("Replacing push target URLs: %s -> %s", oldValue, newValue)
	return a.runStep(title, "Push target URL replacement finished", func() error {
		return a.runRemoteWPWithFilteredWarnings(ctx, projectRoot, target, searchReplaceCommandArgs(oldValue, newValue)...)
	})
}

// replaceRemoteMultisiteDomains updates wp_site and wp_blogs domain columns on a multisite
// target.
func (a *App) replaceRemoteMultisiteDomains(ctx context.Context, projectRoot string, target RemoteTarget, oldBase string, newBase string) error {
	oldDomain := replacementHost(oldBase)
	newDomain := replacementHost(newBase)
	if oldDomain == "" || newDomain == "" || oldDomain == newDomain {
		return nil
	}
	prefix := strings.TrimSpace(a.remoteWPOutput(ctx, projectRoot, target, "db", "prefix"))
	if !validTablePrefix.MatchString(prefix) {
		return nil
	}

	for _, table := range []string{prefix + "site", prefix + "blogs"} {
		if !a.remoteTableExists(ctx, projectRoot, target, table) {
			continue
		}
		query := fmt.Sprintf("UPDATE `%s` SET domain = %s WHERE domain = %s", table, sqlQuote(newDomain), sqlQuote(oldDomain))
		title := fmt.Sprintf("Replacing push target multisite domains in %s", table)
		if err := a.runStep(title, "Push target multisite domains replaced in "+table, func() error {
			return a.runRemoteWPWithFilteredWarnings(ctx, projectRoot, target, "db", "query", query)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) remoteIsMultisite(ctx context.Context, projectRoot string, target RemoteTarget) bool {
	if err := a.runRemoteWPSilent(ctx, projectRoot, target, "core", "is-installed", "--network"); err == nil {
		return true
	}
	value := a.remoteWPOutputSilent(ctx, projectRoot, target, "config", "get", "MULTISITE")
	return isTruthyConfigValue(value)
}

func (a *App) remoteTableExists(ctx context.Context, projectRoot string, target RemoteTarget, table string) bool {
	output := a.remoteWPOutput(ctx, projectRoot, target, "db", "tables", "--all-tables-with-prefix", "--format=csv")
	return lineSetContains(output, table)
}

func (a *App) runRemoteWPWithFilteredWarnings(ctx context.Context, projectRoot string, target RemoteTarget, args ...string) error {
	return a.runSSHWithFilteredWarnings(ctx, projectRoot, target, a.remoteWPCommand(target, args...))
}

func (a *App) runRemoteWPSilent(ctx context.Context, projectRoot string, target RemoteTarget, args ...string) error {
	return a.runSSHSilent(ctx, projectRoot, target, a.remoteWPCommand(target, args...))
}

// remoteWPOutput captures WP-CLI output from the push target and suppresses failures.
func (a *App) remoteWPOutput(ctx context.Context, projectRoot string, target RemoteTarget, args ...string) string {
	output, err := a.outputSSH(ctx, projectRoot, target, a.remoteWPCommand(target, args...))
	if err != nil {
		return ""
	}
	return output
}

func (a *App) remoteWPOutputSilent(ctx context.Context, projectRoot string, target RemoteTarget, args ...string) string {
	output, err := a.outputSSHSilent(ctx, projectRoot, target, a.remoteWPCommand(target, args...))
	if err != nil {
		return ""
	}
	return output
}

// remoteWPCommand constructs the remote shell command needed to run WP-CLI over SSH
// without loading site plugins and themes.
func (a *App) remoteWPCommand(target RemoteTarget, args ...string) string {
	return a.remoteWPCommandWithFlags(target, wpSkipExtensionFlags, args...)
}

// remoteWPCommandWithFlags constructs the remote WP-CLI shell command with explicit global flags.
func (a *App) remoteWPCommandWithFlags(target RemoteTarget, flags []string, args ...string) string {
	parts := []string{
		"set -eu;",
		"cd " + shellQuote(trimTrailingSlash(target.RemotePath)) + ";",
		a.remoteWPCLIPrelude(target),
		"wp_ssh_wp",
		shellQuote("--allow-root"),
	}
	for _, arg := range append(append([]string{}, flags...), args...) {
		parts = append(parts, shellQuote(arg))
	}
	return strings.Join(parts, " ")
}

// pushURLCachePath stores the detected target URL between db-push and post-push.
func pushURLCachePath(projectRoot string) string {
	return filepath.Join(downloadsDir(projectRoot), "wp-ssh-push-url.txt")
}

// writePushURLCache persists the remote URL detected before DB import.
func writePushURLCache(projectRoot string, target RemoteTarget, value string) error {
	if value == "" {
		return nil
	}
	path := pushURLCachePath(projectRoot)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body := fmt.Sprintf("target=%s:%s\nurl=%s\n", sshTarget(target), trimTrailingSlash(target.RemotePath), trimTrailingSlash(value))
	return os.WriteFile(path, []byte(body), 0o644)
}

// readPushURLCache returns the pre-import target URL when available.
func readPushURLCache(projectRoot string, target RemoteTarget) string {
	contents, err := os.ReadFile(pushURLCachePath(projectRoot))
	if err != nil {
		return ""
	}
	expected := fmt.Sprintf("%s:%s", sshTarget(target), trimTrailingSlash(target.RemotePath))
	values := envMap(strings.Split(string(contents), "\n"))
	if values["target"] != expected {
		return ""
	}
	return trimTrailingSlash(values["url"])
}

// removeLocalDBDump deletes a dump an earlier run left in the scratch directory.
func removeLocalDBDump(projectRoot string) error {
	if err := os.Remove(filepath.Join(downloadsDir(projectRoot), "db.sql.gz")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// checkPushTablePrefix stops a push before anything changes on the target when the
// target's wp-config.php uses another table prefix than the local database. The push
// keeps the target's wp-config.php, so its WordPress would go on reading its old tables.
// An unknown prefix on either side, such as a target without WordPress yet, skips it.
func (a *App) checkPushTablePrefix(ctx context.Context, projectRoot string, cfg Config) error {
	remote := parseTablePrefix(a.remoteWPOutputSilent(ctx, projectRoot, cfg.pushTarget(), "config", "get", "table_prefix"))
	if remote == "" {
		return nil
	}
	local := a.localTablePrefix(ctx, projectRoot, cfg)
	if local == "" || local == remote {
		return nil
	}
	return fmt.Errorf("fatal: the push target uses the table prefix %s, but the local database uses %s; the push keeps the target's wp-config.php, so its WordPress would not see the pushed tables. Set $table_prefix = '%s'; in the target's wp-config.php first, or push to a target that uses %s", remote, local, local, local)
}
