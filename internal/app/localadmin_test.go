package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// localAdminWP answers like a pseudonymized copy on a single site without the account.
func localAdminWP(argsFile string, overrides string) string {
	return "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + shellQuote(argsFile) + "\ncase \"$*\" in\n" + overrides + `
  *'config get table_prefix'*) echo abc_ ;;
  *wp_ssh_bridge_pseudonymized*) echo 2026-11-04T10:00:00Z ;;
  *'user get'*) echo 'Error: Invalid user' >&2; exit 1 ;;
  *'is-installed --network'*|*'config get MULTISITE'*) exit 1 ;;
esac
`
}

func runCreateLocalAdmin(t *testing.T, overrides string, cfg Config, mode runtimeMode) (calls string, output string) {
	t.Helper()
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "wp-args.txt")
	installFakeCommand(t, dir, "wp", localAdminWP(argsFile, overrides))
	combined := bytes.Buffer{}
	app := newApp(strings.NewReader(""), &combined, &combined)
	app.createLocalAdmin(context.Background(), dir, cfg, mode)
	contents, err := os.ReadFile(argsFile)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(contents), combined.String()
}

func TestLocalAdminDevelopmentURL(t *testing.T) {
	for _, raw := range []string{
		"http://localhost:8888/site", "localhost:8888", "127.0.0.1",
		"http://[::1]:8080/", "projekt.local", "HTTPS://Shop.DEMO.TEST/path",
		"https://projekt.ddev.site:443", "http://demo.local/wordpress/",
	} {
		if !localAdminDevelopmentURL(raw) {
			t.Errorf("expected a development URL: %q", raw)
		}
	}
	for _, raw := range []string{
		"", "https://staging.example.com", "https://localhost.example.com",
		"https://projekt.test.example.com", "https://evil.localhost", "https://ddev.site",
		"https://notddev.site", "https://example.com/path/.test", "https://example.com?next=project.local",
		"https://localhost@evil.com", "https://evil.com@localhost", "https://foo..test",
		"https://.test", "https://-a.local", "https://localhost:",
		"localhost:0", "localhost:65536", "localhost:bad",
		"https://bad:80:90.test", "http://[localhost]", "//example.test",
		"ftp://example.test", "https://bad\\name.local", "http://127.0.0.12",
		"https://project.test/%zz",
	} {
		if localAdminDevelopmentURL(raw) {
			t.Errorf("unexpected development URL: %q", raw)
		}
	}
}

func TestStandaloneLocalAdminOverrides(t *testing.T) {
	cfg := Config{LocalWPPath: ".", LocalURL: "http://localhost:8888/blog"}
	calls, output := runCreateLocalAdmin(t, "", cfg, modeStandalone)
	if !strings.Contains(calls, "'user_login' => 'admin'") || !strings.Contains(output, "Anyone who can reach") {
		t.Fatalf("default account or warning missing: %s %s", calls, output)
	}
	cfg.LocalAdmin = "none"
	if calls, _ := runCreateLocalAdmin(t, "", cfg, modeStandalone); calls != "" {
		t.Errorf("disabled account: %s", calls)
	}
	cfg.LocalAdmin = "dev:private"
	calls, output = runCreateLocalAdmin(t, "", cfg, modeStandalone)
	if !strings.Contains(calls, "'user_login' => 'dev'") || strings.Contains(output, "private") || strings.Contains(output, "admin / admin") {
		t.Fatalf("incorrect custom account: %s %s", calls, output)
	}
}

func TestCreateLocalAdminByRuntimeAndSetting(t *testing.T) {
	for name, test := range map[string]struct {
		setting string
		mode    runtimeMode
		want    string
	}{
		"DDEV default":       {"", modeDDEV, "'user_login' => 'admin', 'user_pass' => 'admin', 'user_email' => 'local-admin@example.invalid'"},
		"wp-env default":     {"", modeWPEnv, "'user_login' => 'admin'"},
		"standalone default": {"", modeStandalone, ""},
		"standalone opt-in":  {"dev:s3:cret", modeStandalone, "'user_login' => 'dev', 'user_pass' => 's3:cret'"},
		"switched off":       {"none", modeDDEV, ""},
	} {
		t.Run(name, func(t *testing.T) {
			calls, output := runCreateLocalAdmin(t, "", Config{LocalWPPath: ".", LocalAdmin: test.setting}, test.mode)
			if test.want == "" {
				if calls != "" {
					t.Fatalf("expected no WP-CLI calls, got:\n%s", calls)
				}
				return
			}
			if !strings.Contains(calls, test.want) {
				t.Errorf("missing %q in:\n%s", test.want, calls)
			}
			option, create := strings.Index(calls, "option update "+localAdminOption), strings.Index(calls, "wp_insert_user")
			if option < 0 || option > create {
				t.Errorf("the option must be set before the account exists:\n%s", calls)
			}
			if strings.Contains(calls, "super-admin") {
				t.Errorf("single site must not get a super admin:\n%s", calls)
			}
			if strings.Contains(output, "s3:cret") {
				t.Errorf("a chosen password must not be printed:\n%s", output)
			}
		})
	}
}

func TestCreateLocalAdminOnMultisiteIsSuperAdmin(t *testing.T) {
	calls, _ := runCreateLocalAdmin(t, "  *'is-installed --network'*) exit 0 ;;", Config{LocalWPPath: "."}, modeDDEV)
	if !strings.Contains(calls, "super-admin add admin") {
		t.Errorf("missing super admin:\n%s", calls)
	}
}

func TestCreateLocalAdminLeavesRealDataAndExistingAccountsAlone(t *testing.T) {
	for name, overrides := range map[string]string{
		"real data":        "  *wp_ssh_bridge_pseudonymized*) exit 0 ;;",
		"existing account": "  *'user get'*) echo 1 ;;",
	} {
		t.Run(name, func(t *testing.T) {
			calls, output := runCreateLocalAdmin(t, overrides, Config{LocalWPPath: ".", LocalAdmin: "admin:admin"}, modeDDEV)
			if strings.Contains(calls, "wp_insert_user") || strings.Contains(calls, "option update") {
				t.Errorf("nothing may be written:\n%s", calls)
			}
			if !strings.Contains(strings.ToLower(output), "local administrator") {
				t.Errorf("the reason is missing:\n%s", output)
			}
		})
	}
}

func TestCreateLocalAdminFailureIsAWarning(t *testing.T) {
	_, output := runCreateLocalAdmin(t, "  *wp_insert_user*) echo 'Error: nope' >&2; exit 1 ;;", Config{LocalWPPath: "."}, modeDDEV)
	if !strings.Contains(output, "could not be set up") || strings.Contains(output, "Log in with") {
		t.Errorf("output = %s", output)
	}
}

func TestLocalAdminSettingSourcesAndValidation(t *testing.T) {
	cfg := Config{LocalAdmin: "file:pw"}
	cfg.applyEnv([]string{"WP_SSH_LOCAL_ADMIN=env:pw"})
	if cfg.LocalAdmin != "env:pw" {
		t.Errorf("env: LocalAdmin = %q", cfg.LocalAdmin)
	}
	opts, err := parseConfigCommand("pull", []string{"--local-admin", "flag:pw"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := opts.apply(cfg).LocalAdmin; got != "flag:pw" {
		t.Errorf("flag: LocalAdmin = %q", got)
	}
	path := filepath.Join(t.TempDir(), ".wp-ssh.yaml")
	if err := writeConfigFile(path, Config{LocalAdmin: "dev:a:b"}, Config{}); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadConfigPath(path)
	if err != nil || loaded.LocalAdmin != "dev:a:b" {
		t.Errorf("file: LocalAdmin = %q, %v", loaded.LocalAdmin, err)
	}

	for _, value := range []string{"s3cret", "s3cret:", ":s3cret", "--role=x:s3cret", "a b:s3cret", "ad'min:s3cret"} {
		_, _, err := Config{LocalAdmin: value}.localAdminCredentials()
		if err == nil {
			t.Errorf("%q must be rejected", value)
		} else if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("the error repeats the password: %v", err)
		}
	}
}

func TestLocalAdminFlagOnlyAppliesToPull(t *testing.T) {
	app := newApp(strings.NewReader(""), io.Discard, io.Discard)
	for _, command := range []string{"clone", "push"} {
		if err := app.run([]string{command, "--local-admin", "admin:admin"}); err == nil || !strings.Contains(err.Error(), "only applies to pull") {
			t.Errorf("%s: err = %v", command, err)
		}
	}
}

func TestLockLocalAdminInDump(t *testing.T) {
	for name, test := range map[string]struct {
		answer string
		locked bool
	}{
		"created by a pull": {"echo admin", true},
		"no local admin":    {"exit 0", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			installPushProbeWP(t, dir, test.answer)
			dump := filepath.Join(dir, "db.sql.gz")
			packed := bytes.Buffer{}
			writer := gzip.NewWriter(&packed)
			_, _ = writer.Write([]byte("-- Dump completed\n"))
			_ = writer.Close()
			if err := os.WriteFile(dump, packed.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			app := newApp(strings.NewReader(""), io.Discard, io.Discard)
			if err := app.lockLocalAdminInDump(context.Background(), dir, Config{}, dump); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(dump)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			reader, err := gzip.NewReader(file)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			want := "UPDATE `abc_users` SET user_pass = '!pseudonymized' WHERE user_login = 'admin';"
			if !strings.HasPrefix(string(plain), "-- Dump completed\n") || strings.Contains(string(plain), want) != test.locked {
				t.Errorf("dump = %s", plain)
			}
		})
	}
}

func TestLockLocalAdminStopsWhenTheDatabaseCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	installPushProbeWP(t, dir, "exit 1")
	app := newApp(strings.NewReader(""), io.Discard, io.Discard)
	if err := app.lockLocalAdminInDump(context.Background(), dir, Config{}, filepath.Join(dir, "db.sql.gz")); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLocalAdminLoginLength(t *testing.T) {
	if !validLocalAdminLogin(strings.Repeat("x", 60)) || validLocalAdminLogin(strings.Repeat("x", 61)) {
		t.Fatal("local administrator logins must allow at most 60 ASCII characters")
	}
}
