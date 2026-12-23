package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUpdatePlaceholdersInstallsPluginAndDownloadsLogo(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	local := filepath.Join(dir, "local")
	for _, path := range []string{filepath.Join(source, "wp-content/uploads/2026/01"), filepath.Join(local, "wp-content")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "wp-content/uploads/2026/01/it's a logo.png"), []byte("logo"), 0o644); err != nil {
		t.Fatal(err)
	}
	installFakeCommand(t, dir, "wp", `#!/bin/sh
case "$*" in
*"theme mod get custom_logo"*) echo '[{"key":"custom_logo","value":7}]' ;;
*"option get site_icon"*) echo 8 ;;
*"post meta get 7 "*) echo "2026/01/it's a logo.png" ;;
*"post meta get 8 "*) echo "../../wp-config.php" ;;
*) exit 1 ;;
esac
`)
	// Runs the remote command, the last argument, on this machine.
	installFakeSSH(t, dir, `#!/bin/sh
for last; do :; done
case "$last" in *tar*) exec sh -c "$last" ;; esac
`)
	stderr := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &stderr)
	cfg := Config{User: "deploy", Host: "example.com", RemotePath: source, LocalWPPath: "."}

	app.updatePlaceholders(context.Background(), local, cfg)

	plugin := filepath.Join(local, placeholderPluginPath)
	if contents, err := os.ReadFile(plugin); err != nil || !bytes.Equal(contents, placeholderPlugin) {
		t.Fatalf("placeholder plugin not installed: %v", err)
	}
	if contents, err := os.ReadFile(filepath.Join(local, "wp-content/uploads/2026/01/it's a logo.png")); err != nil || string(contents) != "logo" {
		t.Fatalf("logo not downloaded: %v\n%s", err, stderr.String())
	}

	cfg.CloneImages = true
	app.updatePlaceholders(context.Background(), local, cfg)
	if fileExists(plugin) {
		t.Error("a pull with uploads should remove the placeholder plugin")
	}
}

func TestUpdatePlaceholdersHonorsSkipPlaceholders(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "wp-content"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	app.updatePlaceholders(context.Background(), dir, Config{LocalWPPath: ".", SkipPlaceholders: true})
	if fileExists(filepath.Join(dir, placeholderPluginPath)) {
		t.Error("expected no placeholder plugin with SkipPlaceholders")
	}
}

func TestFileSyncsLeaveOutPlaceholderPlugin(t *testing.T) {
	pull, err := buildRsyncExcludes(t.TempDir(), Config{}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(pull, placeholderPluginPath) {
		t.Error("a pull would delete the placeholder plugin")
	}
	if !slices.Contains(buildPushRsyncExcludes(), placeholderPluginPath) {
		t.Error("a push would send the placeholder plugin to the target")
	}
}

func TestBrandImagePathAcceptsOnlyImagesInsideUploads(t *testing.T) {
	for attached, want := range map[string]string{
		"2026/01/logo.png\n": "wp-content/uploads/2026/01/logo.png",
		"logo.SVG":           "wp-content/uploads/logo.SVG",
		"../wp-config.png":   "",
		"/etc/logo.png":      "",
		"2026/01/logo.php":   "",
		"a.png\nb.png":       "",
		"":                   "",
	} {
		if got, _ := brandImagePath(attached); got != want {
			t.Errorf("brandImagePath(%q) = %q, want %q", attached, got, want)
		}
	}
}

func TestParseThemeMod(t *testing.T) {
	for output, want := range map[string]string{
		`[{"key":"custom_logo","value":12}]`:   "12",
		`[{"key":"custom_logo","value":"12"}]`: "12",
		`[{"key":"custom_logo","value":""}]`:   "",
		`[]`:                                   "",
		"Error":                                "",
	} {
		if got := parseThemeMod(output); got != want {
			t.Errorf("parseThemeMod(%q) = %q, want %q", output, got, want)
		}
	}
}

func TestMountsMUPlugins(t *testing.T) {
	if !mountsMUPlugins([]string{"wp-content/plugins/x", "wp-content/mu-plugins"}) {
		t.Error("expected a mounted mu-plugins directory to be detected")
	}
	if mountsMUPlugins([]string{"wp-content/plugins/x", "wp-content/mu-plugins/own.php"}) {
		t.Error("a single mounted file does not hide the directory")
	}
}

func TestSkipPlaceholdersConfigEnvAndFlag(t *testing.T) {
	cfg := Config{}
	cfg.applyEnv([]string{"WP_SSH_SKIP_PLACEHOLDERS=true"})
	if !cfg.SkipPlaceholders {
		t.Error("expected WP_SSH_SKIP_PLACEHOLDERS to set SkipPlaceholders")
	}
	opts, err := parseConfigCommand("pull", []string{"--skip-placeholders"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.apply(Config{}).SkipPlaceholders {
		t.Error("expected --skip-placeholders to set SkipPlaceholders")
	}
	path := filepath.Join(t.TempDir(), ".wp-ssh.yaml")
	if err := os.WriteFile(path, []byte("skip_placeholders: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := readConfigFile(path)
	if err != nil || !loaded.SkipPlaceholders {
		t.Errorf("expected skip_placeholders config key to set SkipPlaceholders, err = %v", err)
	}
}
