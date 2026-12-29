package app

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const (
	// localAdminOption holds the login of the account a pull created, so a push can tell it
	// from a real account of the same name.
	localAdminOption = "wp_ssh_bridge_local_admin"
	localAdminNone   = "none"
	// A pull creates this account only in DDEV and wp-env, which serve this machine. A
	// standalone directory may be the web root of a reachable server.
	defaultLocalAdmin = "admin:admin"
	// lockedPassword is no hash, so WordPress accepts no password for it.
	lockedPassword = "!pseudonymized"
)

var localAdminName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@-]*$`)

func validLocalAdminLogin(login string) bool {
	// The allowed characters are ASCII. Checking the byte length separately
	// avoids expanding 59 optional character classes at process startup.
	return len(login) <= 60 && localAdminName.MatchString(login)
}

// localAdminCredentials splits local_admin; an empty login means no account is wanted.
func (cfg Config) localAdminCredentials() (login string, password string, err error) {
	if cfg.LocalAdmin == "" || cfg.LocalAdmin == localAdminNone {
		return "", "", nil
	}
	login, password, ok := strings.Cut(cfg.LocalAdmin, ":")
	// The value may hold a password, so the message does not repeat it.
	if !ok || !validLocalAdminLogin(login) || password == "" || strings.ContainsAny(password, "\r\n") {
		return "", "", errors.New("local_admin must be login:password, for example admin:admin, or none; the login may contain letters, numbers, and _ . @ -")
	}
	return login, password, nil
}

// createLocalAdmin adds an administrator to a pseudonymized local copy, where no production
// login works anymore. A copy with real data gets none: its logins still work, and a later
// push would carry the account to the live site. The site is complete without the account,
// so a failure is only a warning.
func (a *App) createLocalAdmin(ctx context.Context, root string, cfg Config, mode runtimeMode) {
	explicit := cfg.LocalAdmin != ""
	if !explicit && (mode == modeDDEV || mode == modeWPEnv) {
		cfg.LocalAdmin = defaultLocalAdmin
	}
	login, password, err := cfg.localAdminCredentials()
	if err != nil {
		a.UI.Warning("Could not create the local administrator: %s", err)
		return
	}
	if login == "" {
		return
	}
	marker, err := a.localOption(ctx, root, cfg, pseudonymizedOption)
	if err != nil {
		a.UI.Warning("Could not create the local administrator: %s", err)
		return
	}
	if !pseudonymizedMarkerValue.MatchString(marker) {
		if explicit {
			a.UI.Info("No local administrator created: the local database holds real data, so its own logins work.")
		}
		return
	}
	if _, err := a.wpOutputSilent(ctx, root, cfg, "user", "get", login, "--field=ID"); err == nil {
		// Either a DDEV pull without the database, or an account kept on purpose.
		a.UI.Info("Local administrator not created: an account named %s already exists and stays as it is.", login)
		return
	}

	if err := a.runStep("Creating local administrator", "Local administrator "+login+" created", func() error {
		// The option comes first, so no account exists that a push would not recognize.
		if err := a.runWPWithFilteredWarnings(ctx, root, cfg, "option", "update", localAdminOption, login, "--autoload=no"); err != nil {
			return err
		}
		email := "local-admin@" + defaultString(cfg.PseudonymizeEmailDomain, defaultPseudonymEmailDomain)
		if err := a.runWPWithFilteredWarnings(ctx, root, cfg, "eval", createLocalAdminPHP(login, password, email)); err != nil {
			return err
		}
		if a.isMultisite(ctx, root, cfg) {
			return a.runWPWithFilteredWarnings(ctx, root, cfg, "super-admin", "add", login)
		}
		return nil
	}); err != nil {
		a.UI.Warning("The pull is complete, but the local administrator could not be set up: %s", err)
		return
	}
	if cfg.LocalAdmin == defaultLocalAdmin {
		a.UI.Info("Log in with %s / %s. Choose another account with local_admin, or none to switch this off.", login, password)
	} else {
		a.UI.Info("Log in as %s with the password from local_admin.", login)
	}
}

// createLocalAdminPHP inserts the account directly, because `wp user create` applies the
// signup rules on multisite, which reserve the name admin.
func createLocalAdminPHP(login string, password string, email string) string {
	return fmt.Sprintf("is_int(wp_insert_user(array('user_login' => %s, 'user_pass' => %s, 'user_email' => %s, 'display_name' => 'Local admin', 'role' => 'administrator'))) || WP_CLI::error('WordPress did not accept the account.');",
		phpStringLiteral(login), phpStringLiteral(password), phpStringLiteral(email))
}

// localOption reads an option without loading WordPress where possible, so a site that fails
// to load cannot pass as a database without the option. Without a readable prefix, WordPress
// is all there is.
func (a *App) localOption(ctx context.Context, root string, cfg Config, name string) (string, error) {
	var output string
	var err error
	if prefix := a.localTablePrefix(ctx, root, cfg); prefix != "" {
		output, err = a.wpOutputSilent(ctx, root, cfg, "db", "query", "SELECT option_value FROM `"+prefix+"options` WHERE option_name = '"+name+"'", "--skip-column-names")
		if err != nil {
			return "", err
		}
	} else if output, err = a.wpOutputSilent(ctx, root, cfg, "option", "get", name); err != nil {
		return "", nil
	}
	lines := nonEmptyLines(output)
	if len(lines) == 0 {
		return "", nil
	}
	return lines[len(lines)-1], nil
}

// lockLocalAdminInDump keeps the well-known password of the local administrator off a push
// target. The dump may come from DDEV, so the change is appended to it: a gzip file may hold
// several members. The account itself stays, because local content may belong to it.
func (a *App) lockLocalAdminInDump(ctx context.Context, root string, cfg Config, dumpPath string) error {
	login, err := a.localOption(ctx, root, cfg, localAdminOption)
	if err != nil {
		return fmt.Errorf("could not check whether the local database holds a local administrator, so the push stops: %w", err)
	}
	if !validLocalAdminLogin(login) {
		return nil
	}
	prefix := a.localTablePrefix(ctx, root, cfg)
	if prefix == "" {
		return fmt.Errorf("the local administrator %s cannot be locked for the push, because the local table prefix could not be read; delete the account first", login)
	}
	file, err := os.OpenFile(dumpPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	writer := gzip.NewWriter(file)
	_, writeErr := fmt.Fprintf(writer, "\nUPDATE `%susers` SET user_pass = %s WHERE user_login = %s;\nDELETE FROM `%soptions` WHERE option_name = '%s';\n",
		prefix, sqlQuote(lockedPassword), sqlQuote(login), prefix, localAdminOption)
	if err := errors.Join(writeErr, writer.Close(), file.Close()); err != nil {
		return err
	}
	a.UI.Info("The local administrator %s is pushed without a working password.", login)
	return nil
}
