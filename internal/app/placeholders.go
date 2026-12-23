package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// placeholderPluginPath is where a pull without uploads puts the must-use plugin that
// answers for the missing images. File syncs leave it out in both directions, so it never
// reaches a push target and a pull does not delete it.
const placeholderPluginPath = "wp-content/mu-plugins/wp-ssh-bridge-placeholders.php"

//go:embed assets/wp-ssh-bridge-placeholders.php
var placeholderPlugin []byte

// updatePlaceholders installs the placeholder plugin after a pull that left the uploads
// out, and removes it when they came along or placeholders are switched off. The site
// works without it, so problems are warnings.
func (a *App) updatePlaceholders(ctx context.Context, projectRoot string, cfg Config) {
	wpRoot := localWPRoot(projectRoot, cfg)
	plugin := filepath.Join(wpRoot, filepath.FromSlash(placeholderPluginPath))
	if cfg.CloneImages || cfg.SkipPlaceholders {
		if err := os.Remove(plugin); err != nil && !errors.Is(err, os.ErrNotExist) {
			a.UI.Warning("Could not remove the placeholder image plugin: %s", err)
		}
		return
	}
	// Without the standard layout there is no place WordPress would load the plugin from.
	if info, err := os.Stat(filepath.Join(wpRoot, "wp-content")); err != nil || !info.IsDir() {
		return
	}
	if isWPEnvRoot(projectRoot) {
		if status, ok := wpEnvStatus(projectRoot); ok && mountsMUPlugins(wpEnvContainerMounts(status.InstallPath)) {
			a.UI.Warning("Skipping placeholder images: wp-env mounts your own wp-content/mu-plugins over the pulled one.")
			return
		}
	}

	if err := a.runStep("Setting up placeholders for images left out", "Placeholders set up for images left out", func() error {
		if err := os.MkdirAll(filepath.Dir(plugin), 0o755); err != nil {
			return err
		}
		return os.WriteFile(plugin, placeholderPlugin, 0o644)
	}); err != nil {
		a.UI.Warning("Images the pull left out stay missing: %s", err)
		return
	}
	if err := a.pullBrandImages(ctx, projectRoot, cfg); err != nil {
		a.UI.Warning("Could not download the site logo, so placeholders show the site title: %s", err)
	}
}

// mountsMUPlugins reports whether wp-env mounts a directory that hides the pulled
// mu-plugins directory.
func mountsMUPlugins(mounts []string) bool {
	for _, mount := range mounts {
		switch strings.Trim(mount, "/") {
		case "wp-content", "wp-content/mu-plugins":
			return true
		}
	}
	return false
}

// pullBrandImages downloads the originals of the site logo and icon, which the
// placeholders show. Files that exist locally are left alone.
func (a *App) pullBrandImages(ctx context.Context, projectRoot string, cfg Config) error {
	wpRoot := localWPRoot(projectRoot, cfg)
	missing := []string{}
	for _, file := range a.brandImages(ctx, projectRoot, cfg) {
		if !fileExists(filepath.Join(wpRoot, filepath.FromSlash(file))) {
			missing = append(missing, file)
		}
	}
	if len(missing) == 0 {
		return nil
	}

	target := cfg.pullTarget()
	// The native DDEV post-pull runs in its own process, without a preflight.
	if err := a.openSSHSession(ctx, projectRoot, target); err != nil {
		return err
	}
	return a.runStep("Downloading the site logo for placeholders", "Site logo downloaded for placeholders", func() error {
		return a.tarPipeFromRemote(ctx, projectRoot, target, brandImagesCommand(target, missing), wpRoot)
	})
}

// brandImagesCommand packs the files that exist at the source.
func brandImagesCommand(target RemoteTarget, files []string) string {
	quoted := make([]string, 0, len(files))
	for _, file := range files {
		quoted = append(quoted, shellQuote(file))
	}
	return strings.Join([]string{
		"set -eu;",
		"cd " + shellQuote(trimTrailingSlash(target.RemotePath)) + ";",
		"set --;",
		"for file in " + strings.Join(quoted, " ") + "; do",
		`if [ -f "$file" ]; then set -- "$@" "$file"; fi;`,
		"done;",
		`[ $# -gt 0 ] || { echo 'the logo file does not exist at the source' >&2; exit 2; };`,
		`tar -czf - "$@"`,
	}, " ")
}

var attachmentID = regexp.MustCompile(`^[1-9][0-9]*$`)

// brandImages names the logo and icon files of the pulled site, relative to the
// WordPress root.
func (a *App) brandImages(ctx context.Context, projectRoot string, cfg Config) []string {
	logo, _ := a.wpOutputSilent(ctx, projectRoot, cfg, "theme", "mod", "get", "custom_logo", "--format=json")
	icon, _ := a.wpOutputSilent(ctx, projectRoot, cfg, "option", "get", "site_icon")

	files := []string{}
	for _, id := range []string{parseThemeMod(logo), strings.TrimSpace(icon)} {
		if !attachmentID.MatchString(id) {
			continue
		}
		attached, _ := a.wpOutputSilent(ctx, projectRoot, cfg, "post", "meta", "get", id, "_wp_attached_file")
		if file, ok := brandImagePath(attached); ok {
			files = append(files, file)
		}
	}
	return compactStrings(files)
}

// parseThemeMod reads the value from `wp theme mod get <name> --format=json`, where an
// attachment id is a number or a string.
func parseThemeMod(output string) string {
	payload, err := jsonPayload(output)
	if err != nil {
		return ""
	}
	var mods []struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(payload), &mods); err != nil || len(mods) == 0 {
		return ""
	}
	return strings.Trim(string(mods[0].Value), `"`)
}

// brandImagePath turns an attachment's stored path into one below the WordPress root. The
// path comes from the pulled database, so anything but an image inside the uploads
// directory is refused.
func brandImagePath(attached string) (string, bool) {
	attached = strings.TrimSpace(attached)
	if attached == "" || strings.ContainsAny(attached, "\\\r\n\x00") || !filepath.IsLocal(attached) {
		return "", false
	}
	switch strings.ToLower(path.Ext(attached)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg":
		return path.Join("wp-content/uploads", attached), true
	}
	return "", false
}
