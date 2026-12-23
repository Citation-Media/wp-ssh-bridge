package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuildPushRsyncExcludes(t *testing.T) {
	t.Parallel()
	excludes := strings.Join(buildPushRsyncExcludes(), "\n")
	for _, want := range []string{
		".git/",
		".ddev/",
		".wp-ssh/",
		".maintenance",
		"wp-config.php",
		"wp-config-ddev.php",
	} {
		if !strings.Contains(excludes, want) {
			t.Fatalf("push excludes missing %q:\n%s", want, excludes)
		}
	}
	if strings.Contains(excludes, "wp-content/uploads/") {
		t.Fatalf("push excludes should not skip uploads:\n%s", excludes)
	}
}

// A mirror must not delete what a pull only left out, and must still send what exists locally.
func TestPushProtectsWhatAPullLeavesOut(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "rsync.args")
	installFakeSSH(t, dir, "#!/bin/sh\nexit 0\n")
	installFakeCommand(t, dir, "rsync", "#!/bin/sh\nprintf '%s\\n' \"$@\" > "+shellQuote(log)+"\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	app := newApp(strings.NewReader(""), io.Discard, io.Discard)
	cfg := Config{PushUser: "deploy", PushHost: "example.com", PushRemotePath: "/var/www/html", LocalWPPath: "."}
	if err := app.filesPush(context.Background(), dir, cfg, false); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--delete", "--filter=P .env", "--filter=P wp-config.php.*", "--filter=P *.sql", "--filter=P wp-content/uploads/woocommerce_uploads/", "--filter=P wp-content/uploads/woocommerce_uploads/**"} {
		if !strings.Contains(string(args), want+"\n") {
			t.Errorf("rsync args miss %q:\n%s", want, args)
		}
	}
	for _, unwanted := range []string{"--exclude=.env", "--exclude=*.sql", "--exclude=wp-content/uploads/woocommerce_uploads/"} {
		if strings.Contains(string(args), unwanted+"\n") {
			t.Errorf("a local copy of this should still be sent, but rsync got %q", unwanted)
		}
	}
}

// Uploads are only a complete mirror when pulls bring them along.
func TestPushDeletesUploadsOnlyWhenTheyAreCloned(t *testing.T) {
	t.Parallel()
	for _, cloneImages := range []bool{false, true} {
		protected := slices.Contains(filesPullLeavesOut(Config{CloneImages: cloneImages}), "wp-content/uploads/")
		if protected == cloneImages {
			t.Errorf("clone_images %t: uploads protected from deletion = %t", cloneImages, protected)
		}
	}
}

func TestPushURLCacheIsTargetSpecific(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ddev", ".downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := RemoteTarget{User: "deploy", Host: "staging.example.com", RemotePath: "/var/www/html"}
	if err := writePushURLCache(dir, target, "https://staging.example.com/"); err != nil {
		t.Fatalf("writePushURLCache() error = %v", err)
	}
	if got := readPushURLCache(dir, target); got != "https://staging.example.com" {
		t.Fatalf("readPushURLCache() = %q", got)
	}
	other := RemoteTarget{User: "deploy", Host: "prod.example.com", RemotePath: "/var/www/html"}
	if got := readPushURLCache(dir, other); got != "" {
		t.Fatalf("readPushURLCache() for other target = %q", got)
	}
}

func TestDBPushCleansRemoteDumpAfterUploadFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(downloadsDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadsDir(dir), "db.sql.gz"), []byte("dump"), 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "ssh.log")
	installFakeSSH(t, dir, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(logPath)+"\n")
	installFakeCommand(t, dir, "rsync", "#!/bin/sh\nexit 1\n")

	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	err := app.dbPush(context.Background(), dir, Config{
		PushUser:       "deploy",
		PushHost:       "example.com",
		PushRemotePath: "/var/www/html",
		PushURL:        "https://example.com",
	}, false)
	if err == nil {
		t.Fatal("dbPush() succeeded despite a failed database upload")
	}

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "rm -f '/tmp/ddev-") {
		t.Fatalf("push should remove the remote dump after upload failure:\n%s", log)
	}
}

func TestPostPushWarnsWhenPushURLMissing(t *testing.T) {
	dir := t.TempDir()
	installFakeCommand(t, dir, "wp", `#!/bin/sh
exit 1
`)
	stdout := bytes.Buffer{}
	stderr := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)

	err := app.postPush(context.Background(), dir, Config{
		PushUser:       "deploy",
		PushHost:       "staging.example.com",
		PushRemotePath: "/var/www/html",
		LocalURL:       "https://local.test",
	})
	if err != nil {
		t.Fatalf("postPush() error = %v", err)
	}
	if !strings.Contains(stderr.String(), "Skipping push URL replacement because no configured push replacement pairs exist and the local or push target URL could not be detected. Set push_url or WP_SSH_PUSH_URL.") {
		t.Fatalf("missing push URL replacement warning:\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
}

func TestPostPushUsesConfiguredPushDomainReplacements(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "ssh.log")
	installFakeSSH(t, dir, `#!/bin/sh
printf '%s\n' "$*" >> `+shellQuote(logPath)+`
exit 0
`)
	stdout := bytes.Buffer{}
	stderr := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &stdout, &stderr)

	err := app.postPush(context.Background(), dir, Config{
		PushUser:       "deploy",
		PushHost:       "staging.example.com",
		PushRemotePath: "/var/www/html",
		PushDomainReplacements: []DomainReplacement{
			{Old: "example.ddev.site", New: "example.com"},
		},
	})
	if err != nil {
		t.Fatalf("postPush() error = %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}

	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	log := string(logBytes)
	if !strings.Contains(log, "'search-replace' 'example.ddev.site' 'example.com'") {
		t.Fatalf("ssh log missing configured push replacement:\n%s", log)
	}
	if !strings.Contains(log, "'--no-report'") {
		t.Fatalf("ssh log missing low-memory search-replace flag:\n%s", log)
	}
}

func TestRemoteWPCommandQuotesArguments(t *testing.T) {
	t.Parallel()
	target := RemoteTarget{RemotePath: "/home/site/public html", RemoteTmpDir: "/var/tmp"}
	command := newApp(strings.NewReader(""), io.Discard, io.Discard).remoteWPCommand(target, "search-replace", "https://local.test", "https://example.com")
	for _, want := range []string{
		"cd '/home/site/public html';",
		"WP_SSH_WP_CLI_PHAR='/var/tmp/wp-ssh-bridge-wp-cli.phar';",
		"curl -fsSL -o \"$WP_SSH_WP_CLI_PHAR\"",
		"wget -q -O \"$WP_SSH_WP_CLI_PHAR\"",
		"wp_ssh_wp",
		"'search-replace'",
		"'https://local.test'",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("remote command missing %q:\n%s", want, command)
		}
	}
}

func TestLocalWPCommandUsesDownloadedPhar(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	phar := localWPCLIPharPath(dir)
	if err := os.MkdirAll(filepath.Dir(phar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(phar, []byte("#!/usr/bin/env php\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	name, args := localWPCommand(dir, Config{}, "db", "prefix")
	if commandExists("php") {
		if name != "php" || len(args) == 0 || args[0] != phar {
			t.Fatalf("localWPCommand() did not use php phar fallback: name=%q args=%#v", name, args)
		}
	} else if name != phar {
		t.Fatalf("localWPCommand() direct phar name = %q, want %q", name, phar)
	}
	if !strings.Contains(strings.Join(args, " "), "db prefix") {
		t.Fatalf("localWPCommand() missing original args: name=%q args=%#v", name, args)
	}
}

// dbPushToEmptyTarget pushes a prepared dump to a fake target whose WP-CLI reports no
// site URL, as on a first push into an empty directory, and a failing upload.
func dbPushToEmptyTarget(t *testing.T, cfg Config) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(downloadsDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadsDir(dir), "db.sql.gz"), []byte("dump"), 0o644); err != nil {
		t.Fatal(err)
	}
	sshLog := filepath.Join(dir, "ssh.log")
	rsyncLog := filepath.Join(dir, "rsync.log")
	installFakeSSH(t, dir, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(sshLog)+"\n")
	installFakeCommand(t, dir, "rsync", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(rsyncLog)+"\nexit 1\n")
	cfg.PushUser, cfg.PushHost, cfg.PushRemotePath = "deploy", "example.com", "/var/www/html"

	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	err := app.dbPush(context.Background(), dir, cfg, false)
	ssh, _ := os.ReadFile(sshLog)
	rsync, _ := os.ReadFile(rsyncLog)
	return string(ssh), string(rsync), err
}

func TestDBPushStopsBeforeUploadWhenTargetURLIsUnknown(t *testing.T) {
	sshLog, rsyncLog, err := dbPushToEmptyTarget(t, Config{})
	if err == nil || !strings.Contains(err.Error(), "push target URL is unknown") || !strings.Contains(err.Error(), "push_url, WP_SSH_PUSH_URL, or --push-url") {
		t.Fatalf("dbPush() error = %v, want a request for the push target URL", err)
	}
	if rsyncLog != "" || strings.Contains(sshLog, "db import") {
		t.Fatalf("nothing should reach the target before its URL is known:\nssh:\n%s\nrsync:\n%s", sshLog, rsyncLog)
	}
}

func TestDBPushWithoutTargetURLContinuesWhenURLsAreHandledOtherwise(t *testing.T) {
	for name, cfg := range map[string]Config{
		"skip search-replace": {SkipSearchReplace: true},
		"push domain mapping": {PushDomainReplacements: []DomainReplacement{{Old: "example.ddev.site", New: "example.com"}}},
	} {
		_, rsyncLog, err := dbPushToEmptyTarget(t, cfg)
		if err != nil && strings.Contains(err.Error(), "push target URL is unknown") {
			t.Fatalf("%s: dbPush() should not require a push URL: %v", name, err)
		}
		if rsyncLog == "" {
			t.Fatalf("%s: dbPush() should go on to upload the dump", name)
		}
	}
}

func TestLocalDBDumpExportsOnlyTheLocalInstallation(t *testing.T) {
	dir := t.TempDir()
	writeTestWPConfig(t, dir, "wp_", "")
	logPath := installFakeTablesWP(t, dir, "wp_options", "wp_users", "wp_shop_options", "wp_shop_users", "blog_options")
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})

	if err := app.ensureLocalDBDump(context.Background(), dir, Config{}, filepath.Join(downloadsDir(dir), "db.sql.gz")); err != nil {
		t.Fatalf("ensureLocalDBDump() error = %v", err)
	}
	if !strings.Contains(readTestLog(t, logPath), "db export - --add-drop-table --tables=wp_options,wp_users") {
		t.Fatalf("push export should list only the local installation:\n%s", readTestLog(t, logPath))
	}
}

func TestRemoveLocalDBDumpDropsALeftoverSourceDump(t *testing.T) {
	dir := t.TempDir()
	dump := filepath.Join(downloadsDir(dir), "db.sql.gz")
	writeFile(t, dump, "source dump from pull --skip-import")
	if err := removeLocalDBDump(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dump); !os.IsNotExist(err) {
		t.Fatalf("a direct push must not reuse an earlier dump, got err: %v", err)
	}
	if err := removeLocalDBDump(dir); err != nil {
		t.Fatalf("a missing dump is not an error: %v", err)
	}
}

func TestCheckPushTablePrefix(t *testing.T) {
	for name, test := range map[string]struct {
		remote  string
		wantErr bool
	}{
		"different prefix stops": {remote: "stg_", wantErr: true},
		"same prefix continues":  {remote: "abc_"},
		"no WordPress continues": {remote: ""},
	} {
		dir := t.TempDir()
		writeTestWPConfig(t, dir, "abc_", "")
		installFakeTablesWP(t, dir)
		installFakeSSH(t, dir, "#!/bin/sh\nprintf '"+test.remote+"\\n'\n")
		app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})

		err := app.checkPushTablePrefix(context.Background(), dir, Config{PushUser: "deploy", PushHost: "staging.example.com", PushRemotePath: "/var/www/html"})
		if test.wantErr != (err != nil) {
			t.Fatalf("%s: checkPushTablePrefix() error = %v", name, err)
		}
		if test.wantErr && !strings.Contains(err.Error(), "uses the table prefix stg_, but the local database uses abc_") {
			t.Fatalf("%s: unexpected message: %v", name, err)
		}
	}
}

func TestPushRejectsDBReset(t *testing.T) {
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	if err := app.commandPush([]string{"--silent", "--db-reset", "none"}); err == nil || !strings.Contains(err.Error(), "--db-reset only applies to pull and clone") {
		t.Fatalf("commandPush() error = %v, want --db-reset rejected", err)
	}
}
