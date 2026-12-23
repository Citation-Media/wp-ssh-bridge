package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// diviCacheDir holds the static CSS Divi generates, relative to the WordPress root. Divi
// registers no WP-CLI command for it, and its PHP function also purges third-party page
// caches, which on a copied site can reach the production CDN with the copied credentials.
// The files are therefore deleted directly; Divi writes them again on the next visit.
const diviCacheDir = "wp-content/et-cache"

// pageBuilderCache describes the WP-CLI command a page builder registers to rebuild its generated CSS.
type pageBuilderCache struct {
	name    string
	command []string
	network string
}

// pageBuilderCaches lists page builders whose generated CSS goes stale after a database
// transfer. Builders without a WP-CLI command for this are not listed. Page cache plugins are
// left out on purpose: their purge can reach the production CDN with copied credentials, and
// file syncs skip wp-content/cache anyway.
var pageBuilderCaches = []pageBuilderCache{
	{name: "Elementor", command: []string{"elementor", "flush-css"}, network: "--network"},
	{name: "Bricks", command: []string{"bricks", "regenerate_assets"}},
	{name: "Beaver Builder", command: []string{"beaver", "clearcache"}, network: "--network"},
	{name: "Breakdance", command: []string{"breakdance", "clear_cache"}},
	{name: "Oxygen", command: []string{"oxygen", "clear_cache"}},
	{name: "Spectra", command: []string{"spectra", "regenerate-css"}},
	{name: "Automatic.css", command: []string{"acss", "css", "regenerate"}},
}

// rebuildLocalPageBuilderCaches rebuilds page builder CSS in the local WordPress site.
func (a *App) rebuildLocalPageBuilderCaches(ctx context.Context, projectRoot string, cfg Config) {
	if cfg.SkipCacheRebuild {
		return
	}
	a.rebuildPageBuilderCaches("local", a.isMultisite(ctx, projectRoot, cfg), func(args ...string) error {
		name, fullArgs := localWPCommandWithFlags(projectRoot, cfg, nil, args...)
		_, err := a.outputExternal(ctx, projectRoot, name, fullArgs...)
		return err
	})
	cleared, err := clearDirectory(filepath.Join(localWPRoot(projectRoot, cfg), filepath.FromSlash(diviCacheDir)))
	a.reportDiviCache("local", cleared, err)
}

// rebuildRemotePageBuilderCaches rebuilds page builder CSS on the push target.
func (a *App) rebuildRemotePageBuilderCaches(ctx context.Context, projectRoot string, cfg Config) {
	if cfg.SkipCacheRebuild {
		return
	}
	target := cfg.pushTarget()
	a.rebuildPageBuilderCaches("remote", a.remoteIsMultisite(ctx, projectRoot, target), func(args ...string) error {
		_, err := a.outputSSH(ctx, projectRoot, target, a.remoteWPCommandWithFlags(target, nil, args...))
		return err
	})
	output, err := a.outputSSH(ctx, projectRoot, target, remoteClearDiviCacheCommand(target))
	a.reportDiviCache("remote", strings.Contains(output, "cleared"), err)
}

// rebuildPageBuilderCaches runs each page builder command with plugins and themes loaded.
// Builders whose command is not registered are skipped. Failures are reported as warnings
// and never abort the surrounding pull, clone, or push.
func (a *App) rebuildPageBuilderCaches(label string, multisite bool, run func(args ...string) error) {
	for _, builder := range pageBuilderCaches {
		args := append([]string{}, builder.command...)
		if multisite && builder.network != "" {
			args = append(args, builder.network)
		}
		err := run(args...)
		if err != nil && isWPCLIUnknownCommand(err) {
			continue
		}
		if err != nil {
			a.UI.Warning("Could not rebuild %s %s CSS: %s", label, builder.name, err)
			continue
		}
		a.UI.Success("%s %s CSS rebuilt", sentenceCase(label), builder.name)
	}
}

// reportDiviCache stays silent when there was nothing to clear, as on sites without Divi.
func (a *App) reportDiviCache(label string, cleared bool, err error) {
	if err != nil {
		a.UI.Warning("Could not clear %s Divi CSS: %s", label, err)
		return
	}
	if cleared {
		a.UI.Success("%s Divi CSS cleared, Divi rebuilds it on the next visit", sentenceCase(label))
	}
}

// clearDirectory deletes everything inside a directory and reports whether there was
// anything to delete. A missing directory or a symlink is left alone.
func clearDirectory(path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(path, entry.Name())); err != nil {
			return false, err
		}
	}
	return len(entries) > 0, nil
}

// remoteClearDiviCacheCommand is clearDirectory for the push target. It prints "cleared"
// when it deleted something.
func remoteClearDiviCacheCommand(target RemoteTarget) string {
	dir := shellQuote(trimTrailingSlash(target.RemotePath) + "/" + diviCacheDir)
	return strings.Join([]string{
		"set -eu;",
		"dir=" + dir + ";",
		"if [ -d \"$dir\" ] && [ ! -L \"$dir\" ] && [ -n \"$(ls -A \"$dir\")\" ]; then",
		"find \"$dir\" -mindepth 1 -delete;",
		"echo cleared;",
		"fi",
	}, " ")
}

// isWPCLIUnknownCommand detects WP-CLI's error for commands or subcommands no plugin or theme registered.
func isWPCLIUnknownCommand(err error) bool {
	return strings.Contains(err.Error(), "is not a registered")
}
