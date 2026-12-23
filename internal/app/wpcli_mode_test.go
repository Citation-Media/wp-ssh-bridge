package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installFakeRemote runs remote commands in a local shell with a logging wp, so the test
// covers the real shell code.
func installFakeRemote(t *testing.T, wp string) (dir string, wpLog string) {
	t.Helper()
	dir = t.TempDir()
	wpLog = filepath.Join(dir, "wp.log")
	installFakeSSH(t, dir, "#!/bin/sh\nfor last; do :; done\nexec sh -c \"$last\"\n")
	installFakeCommand(t, dir, "wp", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(wpLog)+"\n"+wp+"\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir, wpLog
}

func TestRemoteWPCLIIsProbedOncePerRun(t *testing.T) {
	dir, wpLog := installFakeRemote(t, "exit 0")
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	target := RemoteTarget{User: "deploy", Host: "example.com", RemotePath: dir, RemoteTmpDir: dir}

	if err := app.ensureRemoteWPCLI(context.Background(), dir, target, "push target"); err != nil {
		t.Fatal(err)
	}
	probes := strings.Count(readTestLog(t, wpLog), "cli version")
	for range 3 {
		if err := app.runRemoteWPSilent(context.Background(), dir, target, "option", "get", "home"); err != nil {
			t.Fatal(err)
		}
	}
	log := readTestLog(t, wpLog)
	if got := strings.Count(log, "option get home"); got != 3 {
		t.Fatalf("remote commands reached WP-CLI %d times, want 3:\n%s", got, log)
	}
	if got := strings.Count(log, "cli version"); got != probes {
		t.Fatalf("WP-CLI was probed again after preflight:\n%s", log)
	}
	// Another target may start WP-CLI in another way.
	other := target
	other.Host = "other.example.com"
	if !strings.Contains(app.remoteWPCommand(other, "option", "get", "home"), "wp_ssh_try_wp_cli_phar") {
		t.Fatal("an unchecked target must still be probed")
	}
}

func TestRemoteWPCLIRemembersThePhar(t *testing.T) {
	dir, _ := installFakeRemote(t, "exit 1")
	target := RemoteTarget{User: "deploy", Host: "example.com", RemotePath: dir, RemoteTmpDir: dir}
	pharLog := filepath.Join(dir, "phar.log")
	installFakeCommand(t, dir, wpCLIPharName, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(pharLog)+"\n")
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})

	if err := app.ensureRemoteWPCLI(context.Background(), dir, target, "pull source"); err != nil {
		t.Fatal(err)
	}
	if err := app.runRemoteWPSilent(context.Background(), dir, target, "option", "get", "home"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readTestLog(t, pharLog), "option get home") {
		t.Fatalf("the command did not run through the phar:\n%s", readTestLog(t, pharLog))
	}
}

func TestPostPushAsksOnceForMultisite(t *testing.T) {
	dir, wpLog := installFakeRemote(t, `case "$*" in *is-installed*|*MULTISITE*) exit 1;; esac`)
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	err := app.postPush(context.Background(), dir, Config{
		PushUser: "deploy", PushHost: "example.com", PushRemotePath: dir, PushRemoteTmpDir: dir,
		PushDomainReplacements: []DomainReplacement{{Old: "https://local.test", New: "https://example.com"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	remote := 0
	for _, line := range strings.Split(readTestLog(t, wpLog), "\n") {
		if strings.Contains(line, "is-installed --network") {
			remote++
		}
	}
	if remote != 1 || strings.Count(readTestLog(t, wpLog), "search-replace") != 3 {
		t.Fatalf("want one multisite check and three replacements:\n%s", readTestLog(t, wpLog))
	}
}
