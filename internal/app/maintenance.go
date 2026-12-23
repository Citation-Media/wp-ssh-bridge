package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maintenanceFile is where WordPress keeps maintenance mode, relative to its root. One file
// covers every site of a multisite.
const maintenanceFile = ".maintenance"

// isWPCLISiteNotFound detects a multisite WP-CLI cannot load, because DOMAIN_CURRENT_SITE in
// wp-config.php names no site in the database. That is no broken site but a normal state of a
// transfer: the wp-config.php comes from the source while the database still holds the local
// domains, or an earlier push stopped before it replaced the URLs. `core is-installed`
// succeeds there, and maintenance mode is then set through its file.
func isWPCLISiteNotFound(err error) bool {
	return strings.Contains(err.Error(), "not found") && strings.Contains(err.Error(), "DOMAIN_CURRENT_SITE")
}

// enableRemoteMaintenanceMode puts the remote WordPress site into maintenance mode via
// WP-CLI and reports whether it did. A target without an installed site, such as an
// empty directory before the first push, has no visitors to protect, and WP-CLI cannot
// activate maintenance mode there, so it is skipped instead of failing the push.
func (a *App) enableRemoteMaintenanceMode(ctx context.Context, projectRoot string, target RemoteTarget) (bool, error) {
	if err := a.runRemoteWPSilent(ctx, projectRoot, target, "core", "is-installed"); err != nil {
		a.UI.Info("Skipping remote maintenance mode: no installed WordPress site on the push target yet")
		return false, nil
	}
	return true, a.runStep("Enabling remote maintenance mode", "Remote maintenance mode enabled", func() error {
		_, err := a.outputSSH(ctx, projectRoot, target, a.remoteWPCommand(target, "maintenance-mode", "activate"))
		if err != nil && isWPCLISiteNotFound(err) {
			return a.runSSHQuietSuccess(ctx, projectRoot, target, `printf '<?php $upgrading = %s; ?>' "$(date +%s)" > `+remoteMaintenanceFile(target))
		}
		return err
	})
}

// disableRemoteMaintenanceMode removes maintenance mode from the remote WordPress site.
// Errors are suppressed so this is safe to call from a defer.
func (a *App) disableRemoteMaintenanceMode(ctx context.Context, projectRoot string, target RemoteTarget) {
	err := a.runRemoteWPSilent(ctx, projectRoot, target, "maintenance-mode", "deactivate")
	if err != nil {
		// A multisite cannot be loaded between the import and the URL replacement, so a push
		// that stopped there would leave its target in maintenance mode.
		file := remoteMaintenanceFile(target)
		if a.runSSHSilent(ctx, projectRoot, target, "[ -f "+file+" ] && rm -f "+file) == nil {
			err = nil
		}
	}
	if err != nil {
		a.UI.Warning("Could not disable remote maintenance mode: %s", err)
		return
	}
	a.UI.Success("Remote maintenance mode disabled")
}

func remoteMaintenanceFile(target RemoteTarget) string {
	return shellQuote(trimTrailingSlash(target.RemotePath) + "/" + maintenanceFile)
}

// enableLocalMaintenanceMode puts the local WordPress site into maintenance mode via
// WP-CLI and reports whether it did. A destination without an installed site, such as a
// clone into an empty directory or a new database, or a fresh project's first pull, has
// nothing to protect, and WP-CLI cannot activate maintenance mode there, so it is
// skipped instead of failing the import.
func (a *App) enableLocalMaintenanceMode(ctx context.Context, projectRoot string, cfg Config) (bool, error) {
	if err := a.runWPSilent(ctx, projectRoot, cfg, "core", "is-installed"); err != nil {
		a.UI.Info("Skipping local maintenance mode: no installed WordPress site in the local WordPress root yet")
		return false, nil
	}
	return true, a.runStep("Enabling local maintenance mode", "Local maintenance mode enabled", func() error {
		_, err := a.wpOutputErr(ctx, projectRoot, cfg, "maintenance-mode", "activate")
		if err != nil && isWPCLISiteNotFound(err) {
			contents := fmt.Sprintf("<?php $upgrading = %d; ?>", time.Now().Unix())
			return os.WriteFile(filepath.Join(localWPRoot(projectRoot, cfg), maintenanceFile), []byte(contents), 0o644)
		}
		return err
	})
}

// disableLocalMaintenanceMode removes maintenance mode from the local WordPress site.
// Errors are suppressed so this is safe to call from a defer.
func (a *App) disableLocalMaintenanceMode(ctx context.Context, projectRoot string, cfg Config) {
	err := a.runWPSilent(ctx, projectRoot, cfg, "maintenance-mode", "deactivate")
	if err != nil && os.Remove(filepath.Join(localWPRoot(projectRoot, cfg), maintenanceFile)) == nil {
		err = nil
	}
	if err != nil {
		a.UI.Warning("Could not disable local maintenance mode: %s", err)
		return
	}
	a.UI.Success("Local maintenance mode disabled")
}
