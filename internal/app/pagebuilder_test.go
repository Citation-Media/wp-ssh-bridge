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

// networkFakeWP is a network of four sites. Bricks runs on the main site and on two subsites
// with the same setup, where it fails on one; Breakdance runs on one subsite only.
const networkFakeWP = `case "$*" in
*"core is-installed --network"*) exit 0 ;;
*get_sites*) printf 'Notice: noise\n\nwp-ssh-site=aaa\texample.com/\n\nwp-ssh-site=bbb\texample.com/second/\n\nwp-ssh-site=aaa\tthird.test/\n\nwp-ssh-site=aaa\tfourth.example.com/\n'; exit 0 ;;
*"--url=example.com/second/ breakdance clear_cache"*) exit 0 ;;
*"--url=example.com/second/"*) ;;
*"--url=third.test/ bricks regenerate_assets"*) echo "Error: Bricks exploded." >&2; exit 1 ;;
*"--url="*" bricks regenerate_assets"*) exit 0 ;;
esac
echo "Error: 'x' is not a registered wp command. See 'wp help' for available commands." >&2
exit 1
`

// networkBuilderCalls returns the calls that load plugins: every site that runs a builder,
// and one site of each setup that does not.
func networkBuilderCalls() string {
	calls := []string{}
	for _, builder := range pageBuilderCaches {
		sites := []string{"example.com/", "example.com/second/"}
		if builder.name == "Bricks" {
			sites = append(sites, "third.test/", "fourth.example.com/")
		}
		for _, site := range sites {
			calls = append(calls, "--url="+site+" "+strings.Join(builder.command, " "))
		}
	}
	return strings.Join(calls, "\n")
}

func assertNetworkBuilderCalls(t *testing.T, log string, stdout string, stderr string, label string) {
	t.Helper()
	calls := []string{}
	for _, line := range strings.Split(log, "\n") {
		if at := strings.Index(line, "--url="); at >= 0 {
			calls = append(calls, line[at:])
		}
	}
	if got := strings.Join(calls, "\n"); got != networkBuilderCalls() {
		t.Errorf("builder calls:\n%s\nwant:\n%s", got, networkBuilderCalls())
	}
	for _, want := range []string{label + " Bricks CSS rebuilt on 2 sites", label + " Breakdance CSS rebuilt on 1 site"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stderr, "Bricks CSS on third.test/: ") || !strings.Contains(stderr, "Bricks exploded") {
		t.Errorf("missing the warning for the failing site:\n%s", stderr)
	}
}

func TestRebuildLocalPageBuilderCachesCoversEverySiteOfANetwork(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "wp-args.txt")
	installFakeCommand(t, dir, "wp", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(argsFile)+"\n"+networkFakeWP)
	stdout, stderr := bytes.Buffer{}, bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)

	app.rebuildLocalPageBuilderCaches(context.Background(), dir, Config{LocalWPPath: "."})

	log, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	assertNetworkBuilderCalls(t, string(log), stdout.String(), stderr.String(), "Local")
}

// The remote commands run in a real shell, so the quoting of the PHP code is covered too.
func TestRebuildRemotePageBuilderCachesCoversEverySiteOfANetwork(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "wp-args.txt")
	installFakeCommand(t, dir, "wp", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(argsFile)+"\n"+networkFakeWP)
	installFakeSSH(t, dir, "#!/bin/sh\nfor last; do :; done\nexec sh -c \"$last\"\n")
	stdout, stderr := bytes.Buffer{}, bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)
	cfg := Config{PushUser: "deploy", PushHost: "example.com", PushRemotePath: dir}
	app.remoteWPCLIModes = map[string]string{remoteTargetKey(cfg.pushTarget()): "wp"}

	app.rebuildRemotePageBuilderCaches(context.Background(), dir, cfg)

	log, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	assertNetworkBuilderCalls(t, string(log), stdout.String(), stderr.String(), "Remote")
}

func TestRebuildPageBuilderCachesFallsBackToTheMainSite(t *testing.T) {
	dir := t.TempDir()
	installFakeCommand(t, dir, "wp", "#!/bin/sh\ncase \"$*\" in *--network*) exit 0 ;; esac\n"+pageBuilderFakeWP)
	stdout, stderr := bytes.Buffer{}, bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)

	app.rebuildLocalPageBuilderCaches(context.Background(), dir, Config{LocalWPPath: "."})

	if !strings.Contains(stderr.String(), "rebuilt on its main site only") || !strings.Contains(stdout.String(), "Local Elementor CSS rebuilt\n") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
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
