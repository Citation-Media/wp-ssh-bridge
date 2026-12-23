package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pageBuilderFakeWP registers Elementor, reports Bricks as missing, and fails Beaver Builder.
const pageBuilderFakeWP = `case "$*" in
*elementor*) exit 0 ;;
*spectra*|*acss*) exit 0 ;;
*breakdance*|*oxygen*) echo "Error: 'x' is not a registered wp command. See 'wp help' for available commands." >&2; exit 1 ;;
*bricks*) echo "Error: 'bricks' is not a registered wp command. See 'wp help' for available commands." >&2; exit 1 ;;
*beaver*) echo "Error: Beaver Builder exploded." >&2; exit 1 ;;
*) exit 1 ;;
esac
`

func TestRebuildLocalPageBuilderCachesLoadsPluginsAndReportsFailures(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "wp-args.txt")
	installFakeCommand(t, dir, "wp", `#!/bin/sh
printf '%s\n' "$*" >> `+shellQuote(argsFile)+`
`+pageBuilderFakeWP)
	stdout := bytes.Buffer{}
	stderr := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)

	app.rebuildLocalPageBuilderCaches(context.Background(), dir, Config{LocalWPPath: "."})

	argsBytes, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(argsBytes)), "\n") {
		isBuilderCommand := strings.Contains(line, "elementor") || strings.Contains(line, "bricks") || strings.Contains(line, "beaver")
		if isBuilderCommand && strings.Contains(line, "--skip-plugins") {
			t.Errorf("page builder command must load plugins: %s", line)
		}
	}
	if !strings.Contains(string(argsBytes), "elementor flush-css") {
		t.Errorf("missing Elementor command:\n%s", argsBytes)
	}
	if !strings.Contains(stdout.String(), "Local Elementor CSS rebuilt") {
		t.Errorf("missing Elementor success:\n%s", stdout.String())
	}
	for _, command := range []string{"breakdance clear_cache", "oxygen clear_cache", "spectra regenerate-css", "acss css regenerate"} {
		if !strings.Contains(string(argsBytes), command) {
			t.Errorf("missing %q:\n%s", command, argsBytes)
		}
	}
	if !strings.Contains(stdout.String(), "Local Automatic.css CSS rebuilt") {
		t.Errorf("missing Automatic.css success:\n%s", stdout.String())
	}
	for _, name := range []string{"Bricks", "Breakdance", "Oxygen", "Divi"} {
		if strings.Contains(stdout.String()+stderr.String(), name) {
			t.Errorf("%s is not installed and should be skipped silently:\nstdout:\n%s\nstderr:\n%s", name, stdout.String(), stderr.String())
		}
	}
	if !strings.Contains(stderr.String(), "Could not rebuild local Beaver Builder CSS") || !strings.Contains(stderr.String(), "Beaver Builder exploded") {
		t.Errorf("missing Beaver Builder warning with details:\n%s", stderr.String())
	}
}

func TestRebuildRemotePageBuilderCachesUsesNetworkFlagOnMultisite(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "ssh-args.txt")
	installFakeSSH(t, dir, `#!/bin/sh
printf '%s\n' "$*" >> `+shellQuote(argsFile)+`
case "$*" in
*"'core' 'is-installed' '--network'"*) exit 0 ;;
esac
`+pageBuilderFakeWP)
	stdout := bytes.Buffer{}
	stderr := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)

	cfg := Config{PushUser: "deploy", PushHost: "example.com", PushRemotePath: "/var/www/html"}
	app.rebuildRemotePageBuilderCaches(context.Background(), dir, cfg)

	argsBytes, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(argsBytes), "'--allow-root' 'elementor' 'flush-css' '--network'") {
		t.Errorf("missing multisite Elementor command without skip flags:\n%s", argsBytes)
	}
	if !strings.Contains(stdout.String(), "Remote Elementor CSS rebuilt") {
		t.Errorf("missing Elementor success:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Could not rebuild remote Beaver Builder CSS") {
		t.Errorf("missing Beaver Builder warning:\n%s", stderr.String())
	}
}

func TestRebuildLocalPageBuilderCachesClearsDiviFiles(t *testing.T) {
	dir := t.TempDir()
	installFakeCommand(t, dir, "wp", "#!/bin/sh\n"+pageBuilderFakeWP)
	cache := writeDiviCache(t, dir)
	stdout := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &bytes.Buffer{})

	app.rebuildLocalPageBuilderCaches(context.Background(), dir, Config{LocalWPPath: "."})

	assertDiviCacheEmptied(t, cache)
	if !strings.Contains(stdout.String(), "Local Divi CSS cleared") {
		t.Errorf("missing Divi success:\n%s", stdout.String())
	}
}

// The remote command runs in a real shell, so its quoting and conditions are covered too.
func TestRemoteClearDiviCacheCommand(t *testing.T) {
	root := filepath.Join(t.TempDir(), "it's a site")
	command := remoteClearDiviCacheCommand(RemoteTarget{RemotePath: root + "/"})
	run := func() string {
		t.Helper()
		output, err := exec.Command("sh", "-c", command).CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v\n%s", err, output)
		}
		return strings.TrimSpace(string(output))
	}

	if got := run(); got != "" {
		t.Errorf("without Divi: got %q", got)
	}
	cache := writeDiviCache(t, root)
	if got := run(); got != "cleared" {
		t.Errorf("with Divi files: got %q", got)
	}
	assertDiviCacheEmptied(t, cache)
	if got := run(); got != "" {
		t.Errorf("with an empty cache: got %q", got)
	}
}

func TestClearDirectoryLeavesSymlinksAlone(t *testing.T) {
	dir := t.TempDir()
	cache := writeDiviCache(t, dir)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(cache, link); err != nil {
		t.Fatal(err)
	}
	cleared, err := clearDirectory(link)
	if err != nil || cleared {
		t.Errorf("clearDirectory(symlink) = %v, %v", cleared, err)
	}
	if _, err := os.Stat(filepath.Join(cache, "42", "et-core-unified-42.min.css")); err != nil {
		t.Errorf("symlink target was changed: %v", err)
	}
}

func writeDiviCache(t *testing.T, root string) string {
	t.Helper()
	cache := filepath.Join(root, "wp-content", "et-cache")
	if err := os.MkdirAll(filepath.Join(cache, "42"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "42", "et-core-unified-42.min.css"), []byte("a{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return cache
}

func assertDiviCacheEmptied(t *testing.T, cache string) {
	t.Helper()
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatalf("the cache directory itself should stay: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected an empty cache, found %v", entries)
	}
}

func TestRebuildPageBuilderCachesHonorsSkipCacheRebuild(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "wp-args.txt")
	installFakeCommand(t, dir, "wp", `#!/bin/sh
printf '%s\n' "$*" >> `+shellQuote(argsFile)+`
`)
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})

	app.rebuildLocalPageBuilderCaches(context.Background(), dir, Config{LocalWPPath: ".", SkipCacheRebuild: true})

	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Fatalf("expected no WP-CLI calls with SkipCacheRebuild, stat err = %v", err)
	}
}

func TestSkipCacheRebuildConfigEnvAndFlag(t *testing.T) {
	cfg := Config{}
	cfg.applyEnv([]string{"WP_SSH_SKIP_CACHE_REBUILD=true"})
	if !cfg.SkipCacheRebuild {
		t.Error("expected WP_SSH_SKIP_CACHE_REBUILD to set SkipCacheRebuild")
	}

	opts, err := parseConfigCommand("pull", []string{"--skip-cache-rebuild"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseConfigCommand() error = %v", err)
	}
	if !opts.apply(Config{}).SkipCacheRebuild {
		t.Error("expected --skip-cache-rebuild to set SkipCacheRebuild")
	}

	path := filepath.Join(t.TempDir(), ".wp-ssh.yaml")
	if err := os.WriteFile(path, []byte("skip_cache_rebuild: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := readConfigFile(path)
	if err != nil {
		t.Fatalf("readConfigFile() error = %v", err)
	}
	if !loaded.SkipCacheRebuild {
		t.Error("expected skip_cache_rebuild config key to set SkipCacheRebuild")
	}
}
