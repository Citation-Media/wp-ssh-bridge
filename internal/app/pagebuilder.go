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
}

// pageBuilderCaches lists page builders whose generated CSS goes stale after a database
// transfer. Builders without a WP-CLI command for this are not listed. Page cache plugins are
// left out on purpose: their purge can reach the production CDN with copied credentials, and
// file syncs skip wp-content/cache anyway.
var pageBuilderCaches = []pageBuilderCache{
	{name: "Elementor", command: []string{"elementor", "flush-css"}},
	{name: "Bricks", command: []string{"bricks", "regenerate_assets"}},
	{name: "Beaver Builder", command: []string{"beaver", "clearcache"}},
	{name: "Breakdance", command: []string{"breakdance", "clear_cache"}},
	{name: "Oxygen", command: []string{"oxygen", "clear_cache"}},
	{name: "Spectra", command: []string{"spectra", "regenerate-css"}},
	{name: "Automatic.css", command: []string{"acss", "css", "regenerate"}},
}

// networkSitesPHP prints every site of a network as marker, a key, and its URL, separated by
// tabs. Sites with the same plugins and theme share a key. It reads the tables directly,
// because WP-CLI empties the list of active plugins when it skips plugins.
const networkSitesPHP = `foreach (get_sites(array('number' => 0)) as $site) { global $wpdb; $table = $wpdb->get_blog_prefix($site->blog_id) . 'options'; $setup = $wpdb->get_col("SELECT option_value FROM $table WHERE option_name IN ('active_plugins', 'stylesheet', 'template') ORDER BY option_name"); echo PHP_EOL, '` + networkSiteMarker + `', md5(serialize($setup)), chr(9), $site->domain, $site->path, PHP_EOL; }`

const networkSiteMarker = "wp-ssh-site="

// networkSite is one site of a multisite. Sites with the same setup register the same commands.
type networkSite struct {
	url   string
	setup string
}

func parseNetworkSites(output string) []networkSite {
	sites := []networkSite{}
	for _, line := range strings.Split(output, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), networkSiteMarker)
		if !ok {
			continue
		}
		if setup, url, ok := strings.Cut(value, "\t"); ok && url != "" {
			sites = append(sites, networkSite{url: url, setup: setup})
		}
	}
	return sites
}

// rebuildLocalPageBuilderCaches rebuilds page builder CSS in the local WordPress site.
func (a *App) rebuildLocalPageBuilderCaches(ctx context.Context, projectRoot string, cfg Config) {
	if cfg.SkipCacheRebuild {
		return
	}
	a.rebuildPageBuilderCaches("local", a.isMultisite(ctx, projectRoot, cfg), func(flags []string, args ...string) (string, error) {
		name, fullArgs := localWPCommandWithFlags(projectRoot, cfg, flags, args...)
		return a.outputExternal(ctx, projectRoot, name, fullArgs...)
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
	a.rebuildPageBuilderCaches("remote", a.remoteIsMultisite(ctx, projectRoot, target), func(flags []string, args ...string) (string, error) {
		return a.outputSSH(ctx, projectRoot, target, a.remoteWPCommandWithFlags(target, flags, args...))
	})
	output, err := a.outputSSH(ctx, projectRoot, target, remoteClearDiviCacheCommand(target))
	a.reportDiviCache("remote", strings.Contains(output, "cleared"), err)
}

// runWPFunc runs WP-CLI on the local site or the push target with explicit global flags.
type runWPFunc func(flags []string, args ...string) (string, error)

// rebuildPageBuilderCaches runs each page builder command with plugins and themes loaded.
// Builders whose command is not registered are skipped. Failures are reported as warnings
// and never abort the surrounding pull, clone, or push.
func (a *App) rebuildPageBuilderCaches(label string, multisite bool, run runWPFunc) {
	if multisite {
		output, err := run(wpSkipExtensionFlags, "eval", networkSitesPHP)
		sites := parseNetworkSites(output)
		if err == nil && len(sites) > 0 {
			a.rebuildNetworkPageBuilderCaches(label, sites, run)
			return
		}
		a.UI.Warning("Could not list the sites of the %s network, so page builder CSS is rebuilt on its main site only.", label)
	}
	for _, builder := range pageBuilderCaches {
		_, err := run(nil, builder.command...)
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

// rebuildNetworkPageBuilderCaches treats every site of a network on its own: a builder may be
// active on some sites only, keeps its CSS per site, and mostly has no network-wide command.
func (a *App) rebuildNetworkPageBuilderCaches(label string, sites []networkSite, run runWPFunc) {
	for _, builder := range pageBuilderCaches {
		rebuilt := 0
		// A setup without the command is tried once, not on each of its sites.
		missing := map[string]bool{}
		for _, site := range sites {
			if missing[site.setup] {
				continue
			}
			_, err := run([]string{"--url=" + site.url}, builder.command...)
			if err != nil && isWPCLIUnknownCommand(err) {
				missing[site.setup] = true
				continue
			}
			if err != nil {
				a.UI.Warning("Could not rebuild %s %s CSS on %s: %s", label, builder.name, site.url, err)
				continue
			}
			rebuilt++
		}
		if rebuilt > 0 {
			a.UI.Success("%s %s CSS rebuilt on %d %s", sentenceCase(label), builder.name, rebuilt, pluralNoun(rebuilt, "site"))
		}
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
