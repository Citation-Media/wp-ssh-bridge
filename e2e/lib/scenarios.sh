# shellcheck shell=bash
# Scenarios for `wpsb-e2e test`, sourced by wpsb-e2e. Each one seeds the
# machines it needs, runs the CLI inside the containers, and asserts on the
# databases and files rather than on the CLI's own success lines.
#
# The CLI output of the last run is kept in e2e/.state/last-run.log.
#
# Scenarios come in suites: `containers` needs only Docker, `ddev` and
# `wp-env` also start a local project of that runtime on this machine.

source "$E2E_DIR/lib/projects.sh"

SUITE_CONTAINERS="pull pull-placeholders pull-placeholders-scp pull-placeholders-multisite pull-db-reset-none pull-legacy page-builders push-new-host push-prefix-mismatch push-keeps-maintenance push-after-skip-import push-keeps-pull-omissions push-keeps-uploads push-refuses-pseudonyms clone-existing-site clone-db-prefix clone-foreign-table pseudonymize-shop pseudonymize-shop-legacy-orders pseudonymize-hardened-host pseudonymize-keep-users pseudonymize-project-rules pseudonymize-multisite pseudonymize-fails-closed pseudonymize-skip pseudonymize-clone local-admin local-admin-multisite multisite-pull multisite-pull-scp multisite-push multisite-push-scp multisite-clone multisite-clone-scp"
SUITE_DDEV="ddev-pull ddev-native-pull ddev-multisite"
SUITE_WPENV="wp-env-pull"
SCENARIOS="$SUITE_CONTAINERS $SUITE_DDEV $SUITE_WPENV"

# The blocked plugins the source runs; see e2e/host/fixtures/blocked-plugins.txt.
BLOCKED_SAMPLE=$(grep -v -e '^#' -e '^$' "$E2E_DIR/host/fixtures/blocked-plugins.txt" | tr '\n' ' ')

describe_scenario() {
    case "$1" in
        pull) echo "standalone pull: prefix alignment, installation-only export, table cleanup, URLs, blocked plugins, uploads" ;;
        pull-placeholders) echo "images left out get stand-ins, the logo and icons arrive, a push sends neither links nor deletions" ;;
        pull-placeholders-scp) echo "the same without rsync, up to the pull that brings the real images" ;;
        pull-placeholders-multisite) echo "the same in a subsite of a network" ;;
        pull-db-reset-none) echo "db_reset none keeps the old local installation's tables" ;;
        pull-legacy) echo "pull through a host without rsync, with exec() disabled and legacy MariaDB names" ;;
        page-builders) echo "cache rebuild runs, a failing builder only warns, --skip-cache-rebuild skips it" ;;
        push-new-host) echo "push into a new host prepared per the migration guide" ;;
        push-keeps-maintenance) echo "the target stays in maintenance mode until its URLs are replaced" ;;
        push-prefix-mismatch) echo "push stops before anything changes when the target uses another prefix" ;;
        push-after-skip-import) echo "push exports the local database even after pull --skip-import" ;;
        push-refuses-pseudonyms) echo "push stops before it overwrites real customers with pseudonyms" ;;
        clone-existing-site) echo "clone on the target replaces the previous installation, keeps neighbours" ;;
        clone-db-prefix) echo "clone --db-prefix renames tables, user_roles, and user meta keys" ;;
        clone-foreign-table) echo "clone stops before the import when it would overwrite a foreign table" ;;
        pseudonymize-shop) echo "real WooCommerce (HPOS and sync) and EDD: no personal data arrives, the shop still works" ;;
        pseudonymize-shop-legacy-orders) echo "WooCommerce orders in posts and postmeta: no personal data arrives" ;;
        pseudonymize-hardened-host) echo "the export streams from a host with exec() disabled and legacy MariaDB names" ;;
        pseudonymize-keep-users) echo "pseudonymize_keep_user_ids keeps a developer's account usable" ;;
        pseudonymize-project-rules) echo "an uncovered table is reported, and a project rule covers it" ;;
        pseudonymize-multisite) echo "network tables, subsites, and super admins" ;;
        pseudonymize-fails-closed) echo "a failing filter leaves nothing behind, on this machine or on the source" ;;
        pseudonymize-skip) echo "--skip-pseudonymize transfers real data, and says so" ;;
        pseudonymize-clone) echo "clone keeps real data and every file" ;;
        push-keeps-uploads) echo "a file push keeps uploads a pull left out, and mirrors them with --clone-images" ;;
        local-admin) echo "a pull creates the local administrator, and a push locks its password" ;;
        local-admin-multisite) echo "the local administrator is a super admin of a network" ;;
        multisite-pull) echo "a network of five sites, twice: every site's URLs, page builders, uploads, and the super admin" ;;
        multisite-pull-scp) echo "the same without rsync" ;;
        multisite-push) echo "a network over an existing one: a failed push recovers, every site keeps its uploads" ;;
        multisite-push-scp) echo "the same without rsync" ;;
        multisite-clone) echo "clone over an existing network: every site's URLs, uploads, and page builders" ;;
        multisite-clone-scp) echo "the same without rsync, with --db-prefix" ;;
        ddev-multisite) echo "a network pulled into DDEV, again over the first copy, and natively" ;;
        push-keeps-pull-omissions) echo "a file push keeps what a pull left out, and still mirrors the rest" ;;
        ddev-pull) echo "direct pull into a DDEV project: tables, URLs, blocked plugins, cache rebuild" ;;
        ddev-native-pull) echo "ddev pull wp-ssh through the generated provider: the same checks" ;;
        wp-env-pull) echo "pull into a wp-env project: tables, URLs, blocked plugins, cache rebuild" ;;
    esac
}

# --- helpers --------------------------------------------------------------------

LAST_LOG="$STATE/last-run.log"
FAILED_CHECKS=0

# Runs the CLI on a machine from a working directory; output goes to the log
# and into $OUT. Returns the CLI's exit status.
cli() { # machine dir args...
    local machine=$1 dir=$2 status=0
    shift 2
    OUT=$(in_machine "$machine" env -C "$dir" wp-ssh-bridge "$@" 2>&1) || status=$?
    {
        printf '\n$ [%s:%s] wp-ssh-bridge %s  (exit %s)\n' "$machine" "$dir" "$*" "$status"
        printf '%s\n' "$OUT"
    } >> "$LAST_LOG"
    return "$status"
}

# Runs a command on this machine with the E2E ssh and CLI on PATH, like cli().
local_run() { # dir cmd...
    local dir=$1 status=0
    shift
    OUT=$(cd "$dir" && with_env "$@" 2>&1) || status=$?
    {
        printf '\n$ [local:%s] %s  (exit %s)\n' "$dir" "$*" "$status"
        printf '%s\n' "$OUT"
    } >> "$LAST_LOG"
    return "$status"
}

# Queries a database directly, bypassing WordPress and its constants. The
# ddev and wp-env databases are reached through their own tooling.
sql() { # database query
    case "$1" in
        ddev | wp-env) project_sql "$1" "$2" ;;
        *) compose exec -T db mariadb -uroot -proot -N -B "$1" -e "$2" ;;
    esac
}

tables() { sql "$1" "SHOW TABLES" | tr '\n' ' '; }

pass() { printf '    \033[32m✓\033[0m %s\n' "$1"; }
fail() {
    printf '    \033[31m✗\033[0m %s\n' "$1"
    [ -z "${2:-}" ] || printf '      %s\n' "$2"
    FAILED_CHECKS=$((FAILED_CHECKS + 1))
}

expect_ok() { # description status
    if [ "$2" -eq 0 ]; then pass "$1"; else fail "$1" "exit status $2; see $LAST_LOG"; fi
}
expect_fail() {
    if [ "$2" -ne 0 ]; then pass "$1"; else fail "$1" "exited 0; see $LAST_LOG"; fi
}
expect_eq() { # description actual expected
    if [ "$2" = "$3" ]; then pass "$1"; else fail "$1" "expected '$3', got '$2'"; fi
}
expect_output() { # text
    case "$OUT" in
        *"$1"*) pass "output says: $1" ;;
        *) fail "output says: $1" "not found; see $LAST_LOG" ;;
    esac
}
expect_no_output() {
    case "$OUT" in
        *"$1"*) fail "output does not say: $1" "found; see $LAST_LOG" ;;
        *) pass "output does not say: $1" ;;
    esac
}
expect_table() { # database table
    case " $(tables "$1") " in
        *" $2 "*) pass "$1 has table $2" ;;
        *) fail "$1 has table $2" "tables: $(tables "$1")" ;;
    esac
}
expect_no_table() {
    case " $(tables "$1") " in
        *" $2 "*) fail "$1 has no table $2" "it is still there" ;;
        *) pass "$1 has no table $2" ;;
    esac
}
# A machine name, or `local` for a path on this machine.
path_exists() { # machine path
    if [ "$1" = local ]; then test -e "$2"; else in_machine "$1" test -e "$2"; fi
}
expect_path() { # machine path
    if path_exists "$1" "$2"; then pass "$1 has $2"; else fail "$1 has $2" "missing"; fi
}
expect_no_path() {
    if path_exists "$1" "$2"; then fail "$1 has no $2" "it exists"; else pass "$1 has no $2"; fi
}
expect_set() { # description value
    if [ -n "$2" ]; then pass "$1"; else fail "$1" "empty"; fi
}
option() { # database prefix name
    sql "$1" "SELECT option_value FROM ${2}options WHERE option_name = '$3'"
}
# Counts the options and post contents that still carry a URL. GUIDs are left
# out: the CLI skips them on purpose, as WordPress asks.
url_rows() { # database prefix url
    sql "$1" "SELECT (SELECT COUNT(*) FROM ${2}options WHERE option_value LIKE '%$3%') + (SELECT COUNT(*) FROM ${2}posts WHERE post_content LIKE '%$3%')"
}

pull_workstation() { cli workstation /work pull --silent "$@"; }

# Real data needs a person at a terminal, so this answers the prompt through a pseudo
# terminal, the way one would. It proves the prompt works, not that it cannot be scripted.
pull_workstation_real() {
    local status=0 line
    line="wp-ssh-bridge pull --silent --skip-pseudonymize"
    for arg in "$@"; do line+=" $arg"; done
    OUT=$(printf 'real data\n' | in_machine workstation env -C /work script -qec "$line" /dev/null 2>&1) || status=$?
    {
        printf '\n$ [workstation:/work] %s  (exit %s)\n' "$line" "$status"
        printf '%s\n' "$OUT"
    } >> "$LAST_LOG"
    return "$status"
}

# WP-CLI against the site of a machine or local project.
site_wp() { # workstation|target|ddev|wp-env args...
    local site=$1
    shift
    case "$site" in
        workstation) in_machine workstation wp --path=/work/public "$@" ;;
        target) in_machine target wp --path=/var/www/site "$@" ;;
        ddev) (cd "$DDEV_DIR" && ddev wp "$@") ;;
        wp-env) wpenv run cli wp "$@" ;;
    esac
}

# Writes a do-nothing plugin under a slug into a WordPress root on this machine,
# as `wpsb-seed plugin-stub` does in the containers.
write_plugin_stub() { # wordpress-root slug
    mkdir -p "$1/wp-content/plugins/$2"
    printf '<?php\n/**\n * Plugin Name: %s (wp-ssh-bridge E2E stand-in)\n * Version: 0.0.0\n */\n' "$2" \
        > "$1/wp-content/plugins/$2/$2.php"
}

# After a pull: no blocked plugin is installed or active, the ordinary plugin
# arrived and stays active, and the one blocked plugin placed locally before
# the pull was removed.
expect_blocked_plugins_cleaned() { # site path-machine wordpress-root
    local active slug
    active=" $(site_wp "$1" plugin list --status=active --field=name 2> /dev/null | tr '\n' ' ') "
    for slug in $BLOCKED_SAMPLE; do
        if path_exists "$2" "$3/wp-content/plugins/$slug"; then
            fail "blocked plugin $slug is gone" "$3/wp-content/plugins/$slug exists"
        else
            case "$active" in
                *" $slug "*) fail "blocked plugin $slug is gone" "it is still active" ;;
                *) pass "blocked plugin $slug is gone" ;;
            esac
        fi
    done
    case "$active" in
        *" wpsb-e2e-keep "*) pass "ordinary plugin wpsb-e2e-keep is active" ;;
        *) fail "ordinary plugin wpsb-e2e-keep is active" "active plugins:$active" ;;
    esac
    expect_output "Removed 1 local-only blocked plugin"
}

# --- scenarios ------------------------------------------------------------------

scenario_pull() {
    seed source workstation
    # A blocked plugin already in the local copy, as after an older pull.
    in_machine workstation wpsb-seed plugin-stub /work/public updraftplus

    local status=0
    pull_workstation --clone-images || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "Local table prefix set to abc_"

    expect_table workstation abc_options
    expect_table workstation abc_wpsb_log
    expect_no_table workstation abc_shop_options
    expect_no_table workstation other_app_sessions
    expect_no_table workstation wp_options
    expect_table workstation unrelated_local

    expect_eq "home in the database is the local URL" "$(option workstation abc_ home)" https://workstation.wpsb.test
    expect_output "WordPress URLs replaced in the database export"
    expect_eq "no source URL left in options and posts" "$(url_rows workstation abc_ source.wpsb.test)" 0
    expect_eq "users arrive pseudonymized" "$(sql workstation "SELECT user_email FROM abc_users WHERE ID = 1")" user-1@example.invalid

    expect_blocked_plugins_cleaned workstation workstation /work/public
    expect_path workstation /work/public/wp-content/uploads/2026/09/wpsb-e2e.txt
    expect_path workstation /work/public/wp-content/mu-plugins/wpsb-e2e-page-builders.php
}

# What a file in the media library is: real, a link with the size of its image, or missing.
media_file() { # machine uploads-directory name
    # shellcheck disable=SC2016 # expanded by the machine's shell
    in_machine "$1" sh -c 'cd "$1" || exit
        if [ -h "$2" ]; then php -r "\$size = getimagesize(\$argv[1]); echo \"link to \$size[0]x\$size[1]\";" "$2"
        elif [ -f "$2" ]; then echo real; else echo missing; fi' sh "$2" "$3"
}

# Whether red or blue prevails in a stand-in, whose palette starts with the background.
image_color() { # machine path
    # shellcheck disable=SC2016 # PHP variables
    in_machine "$1" php -r '$palette = substr(strstr(file_get_contents($argv[1]), "PLTE"), 4, 3); echo ord($palette[0]) > ord($palette[2]) ? "red" : "blue";' "$2"
}

scenario_pull_placeholders() {
    seed source workstation target-site
    local status=0 uploads=wp-content/uploads
    local library=/work/public/$uploads/2026/09 target=/var/www/site/$uploads/2026/09
    pull_workstation || status=$?
    expect_ok "pull succeeds" "$status"
    expect_eq "a photo has a stand-in" "$(media_file workstation "$library" wpsb-photo.png)" "link to 1600x900"
    expect_eq "so does a smaller size of it" "$(media_file workstation "$library" wpsb-photo-300x169.png)" "link to 300x170"
    local name
    for name in wpsb-logo.png wpsb-logo-300x169.png wpsb-icon.png wpsb-small.png wpsb-font.woff2; do
        expect_eq "$name arrives" "$(media_file workstation "$library" "$name")" real
    done
    expect_eq "the database is unchanged" "$(sql workstation "SELECT COUNT(*) FROM abc_postmeta WHERE meta_key = '_wp_attached_file' AND meta_value = '2026/09/wpsb-photo.png'")" 1
    status=0
    pull_workstation || status=$?
    expect_ok "a second pull succeeds" "$status"
    expect_eq "the photo still has a stand-in" "$(media_file workstation "$library" wpsb-photo.png)" "link to 1600x900"

    # The target has the photo, an image this copy does not know, and nothing of the new one.
    local transport
    for transport in "" --force-scp --clone-images; do
        in_machine target sh -c "mkdir -p $target && cd $target && printf photo > wpsb-photo.png && printf x > only-here.png && rm -f new.png"
        in_machine workstation sh -c "printf new > $library/new.png"
        status=0
        cli workstation /work push --silent --skip-db $transport || status=$?
        expect_ok "file push succeeds $transport" "$status"
        expect_eq "the target keeps its photo" "$(in_machine target cat "$target/wpsb-photo.png")" photo
        expect_path target "$target/only-here.png"
        expect_eq "a new image reaches the target" "$(in_machine target cat "$target/new.png")" new
        expect_eq "no link reaches the target" "$(in_machine target find "/var/www/site/$uploads" -type l)" ""
        expect_no_path target "/var/www/site/$uploads/wp-ssh-bridge"
    done

    in_machine workstation sh -c "printf edited > /tmp/edited.png && mv -f /tmp/edited.png $library/wpsb-photo-300x169.png"
    status=0
    cli workstation /work push --silent --skip-db || status=$?
    expect_ok "file push after replacing a stand-in succeeds" "$status"
    expect_eq "a real image in place of a stand-in reaches the target" "$(in_machine target cat "$target/wpsb-photo-300x169.png")" edited
    expect_eq "the target still keeps the photo without one" "$(in_machine target cat "$target/wpsb-photo.png")" photo

    in_machine workstation sh -c "cd /work/public && wp --quiet post delete --force \$(wp post list --post_type=attachment --title=photo --field=ID)" > /dev/null 2>&1
    expect_eq "WordPress deletes a stand-in" "$(media_file workstation "$library" wpsb-photo.png)" missing
    expect_eq "but not the image it links to" \
        "$(in_machine workstation sh -c "ls /work/public/$uploads/wp-ssh-bridge | grep -c '^1600x900-[123].png$'")" 1

    status=0
    pull_workstation || status=$?
    pull_workstation --clone-images || status=$?
    expect_ok "pull with uploads succeeds" "$status"
    expect_eq "the real photo is back" "$(media_file workstation "$library" wpsb-photo.png)" real
    expect_no_path workstation "/work/public/$uploads/wp-ssh-bridge"
}

scenario_pull_placeholders_scp() {
    seed source workstation
    local status=0 library=/work/public/wp-content/uploads/2026/09
    pull_workstation --force-scp || status=$?
    pull_workstation --force-scp || status=$?
    expect_ok "two pulls succeed" "$status"
    expect_output "scp/tar transport"
    expect_eq "a photo has a stand-in" "$(media_file workstation "$library" wpsb-photo.png)" "link to 1600x900"
    expect_eq "the logo arrives" "$(media_file workstation "$library" wpsb-logo.png)" real
    expect_eq "a small image arrives" "$(media_file workstation "$library" wpsb-small.png)" real
    status=0
    pull_workstation --force-scp --clone-images || status=$?
    expect_ok "pull with uploads succeeds" "$status"
    expect_eq "the real photo is back" "$(media_file workstation "$library" wpsb-photo.png)" real
    expect_eq "with its own contents" \
        "$(in_machine workstation md5sum "$library/wpsb-photo.png" | cut -d ' ' -f 1)" \
        "$(in_machine source md5sum /var/www/site/wp-content/uploads/2026/09/wpsb-photo.png | cut -d ' ' -f 1)"
    expect_no_path workstation /work/public/wp-content/uploads/wp-ssh-bridge
}

scenario_pull_placeholders_multisite() {
    seed source-multisite workstation
    in_machine workstation wp --path=/work/public --quiet config set MULTISITE true --raw
    local status=0 library=/work/public/wp-content/uploads/sites/2/2026/09
    pull_workstation --db-reset none || status=$?
    expect_ok "pull succeeds" "$status"
    expect_eq "a subsite's photo has a stand-in" "$(media_file workstation "$library" wpsb-photo.png)" "link to 1600x900"
    expect_eq "a subsite's logo arrives" "$(media_file workstation "$library" wpsb-logo.png)" real
    expect_eq "a subsite's icon arrives" "$(media_file workstation "$library" wpsb-icon.png)" real
    # Main site and subsite have photos of the same name and size, but not the same color.
    expect_eq "a subsite's stand-in is its own" \
        "$(in_machine workstation readlink "$library/wpsb-photo.png" | sed 's/-[123]\.png$//')" ../../../../wp-ssh-bridge/site-2-1600x900
    expect_eq "it shows the subsite's color" "$(image_color workstation "$library/wpsb-photo.png")" red
    expect_eq "the main site keeps its color" \
        "$(image_color workstation /work/public/wp-content/uploads/2026/09/wpsb-photo.png)" blue
}

scenario_pull_db_reset_none() {
    seed source workstation
    local status=0
    pull_workstation --skip-files --db-reset none || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "kept because db_reset is none"
    expect_table workstation wp_options
    expect_table workstation abc_options
}

scenario_pull_legacy() {
    seed source workstation
    local status=0
    pull_workstation --destination wpsb-legacy || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "MariaDB client compatibility enabled"
    expect_output "PHP function compatibility enabled"
    expect_output "falling back to scp/tar"
    expect_table workstation abc_options
    expect_no_table workstation abc_shop_options
    expect_path workstation /work/public/wp-includes/version.php
    expect_eq "a photo has a stand-in" "$(media_file workstation /work/public/wp-content/uploads/2026/09 wpsb-photo.png)" "link to 1600x900"
    expect_eq "the logo arrives" "$(media_file workstation /work/public/wp-content/uploads/2026/09 wpsb-logo.png)" real
}

scenario_page_builders() {
    seed source workstation
    in_machine source wp --path=/var/www/site --quiet option update wpsb_e2e_fail_bricks 1
    in_machine source sh -c 'mkdir -p /var/www/site/wp-content/et-cache/42 && echo "a{}" > /var/www/site/wp-content/et-cache/42/divi.css'

    # With files: the stand-ins are an mu-plugin the pull brings along.
    local status=0
    pull_workstation || status=$?
    expect_ok "pull succeeds although a builder fails" "$status"
    expect_output "Local Elementor CSS rebuilt"
    expect_output "Could not rebuild local Bricks CSS"
    expect_set "Elementor stand-in ran locally" "$(option workstation abc_ wpsb_e2e_elementor_flushed)"
    expect_output "Local Automatic.css CSS rebuilt"
    expect_set "Automatic.css stand-in ran locally" "$(option workstation abc_ wpsb_e2e_acss_regenerated)"
    expect_output "Local Divi CSS cleared"
    expect_no_path workstation /work/public/wp-content/et-cache/42

    sql workstation "DELETE FROM abc_options WHERE option_name = 'wpsb_e2e_elementor_flushed'"
    status=0
    pull_workstation --skip-files --skip-cache-rebuild || status=$?
    expect_ok "pull with --skip-cache-rebuild succeeds" "$status"
    expect_no_output "Elementor CSS rebuilt"
    expect_eq "Elementor stand-in did not run" "$(option workstation abc_ wpsb_e2e_elementor_flushed)" ""
}

scenario_push_new_host() {
    seed source workstation target-config
    local status=0
    pull_workstation_real || status=$?
    expect_ok "pull succeeds" "$status"
    status=0
    cli workstation /work push --silent || status=$?
    expect_ok "push succeeds" "$status"
    expect_output "Skipping remote maintenance mode"
    expect_table target abc_options
    expect_table target abc_wpsb_log
    expect_eq "home on the target is the push URL" "$(option target abc_ home)" https://target.wpsb.test
    expect_eq "no workstation URL on the target" "$(url_rows target abc_ workstation.wpsb.test)" 0
    expect_eq "no source URL on the target" "$(url_rows target abc_ source.wpsb.test)" 0
    expect_set "Elementor stand-in ran on the target" "$(option target abc_ wpsb_e2e_elementor_flushed)"
    expect_eq "target keeps its own database name" \
        "$(in_machine target wp --path=/var/www/site config get DB_NAME)" target
}

scenario_push_keeps_pull_omissions() {
    seed source workstation target-site
    local site=/var/www/site uploads=wp-content/uploads/woocommerce_uploads
    in_machine target sh -c "cd $site && mkdir -p $uploads && printf x > .env && printf x > wp-config.php.bak && printf x > old-dump.sql && printf x > $uploads/product.zip && printf x > stale.txt"
    local status=0
    pull_workstation || status=$?
    expect_ok "pull succeeds" "$status"
    in_machine workstation sh -c "mkdir -p /work/public/$uploads && printf y > /work/public/$uploads/new.zip"
    status=0
    cli workstation /work push --silent --skip-db || status=$?
    expect_ok "file push succeeds" "$status"
    expect_path target "$site/.env"
    expect_path target "$site/wp-config.php.bak"
    expect_path target "$site/old-dump.sql"
    expect_path target "$site/$uploads/product.zip"
    expect_path target "$site/$uploads/new.zip"
    expect_no_path target "$site/stale.txt"
}

scenario_push_keeps_maintenance() {
    seed source workstation
    SEED_PREFIX=abc_ seed target-site
    local status=0
    pull_workstation_real || status=$?
    expect_ok "pull succeeds" "$status"
    status=0
    cli workstation /work push --silent || status=$?
    expect_ok "push succeeds" "$status"
    expect_output "Remote maintenance mode enabled"
    # WP-CLI cannot deactivate a mode the file sync already ended.
    expect_output "Remote maintenance mode disabled"
    expect_no_output "Could not disable remote maintenance mode"
    expect_no_path target /var/www/site/.maintenance
    expect_eq "home on the target is the push URL" "$(option target abc_ home)" https://target.wpsb.test
}

scenario_push_keeps_uploads() {
    seed source workstation target-site
    local site=/var/www/site uploads=wp-content/uploads/2026/09
    in_machine target sh -c "cd $site && mkdir -p $uploads && printf x > $uploads/target.jpg && printf x > stale.txt"
    local status=0
    # Stand-ins would keep the last push from mirroring; pull-placeholders covers that.
    pull_workstation --skip-placeholders || status=$?
    expect_ok "pull without uploads succeeds" "$status"
    expect_no_path workstation /work/public/$uploads/wpsb-e2e.txt
    status=0
    cli workstation /work push --silent --skip-db || status=$?
    expect_ok "file push without local uploads succeeds" "$status"
    expect_path target "$site/$uploads/target.jpg"
    expect_no_path target "$site/stale.txt"

    in_machine workstation sh -c "mkdir -p /work/public/$uploads && printf y > /work/public/$uploads/new.jpg"
    status=0
    cli workstation /work push --silent --skip-db || status=$?
    expect_ok "file push with a new upload succeeds" "$status"
    expect_path target "$site/$uploads/target.jpg"
    expect_path target "$site/$uploads/new.jpg"

    status=0
    cli workstation /work push --silent --skip-db --clone-images || status=$?
    expect_ok "file push with --clone-images succeeds" "$status"
    expect_no_path target "$site/$uploads/target.jpg"
    expect_path target "$site/$uploads/new.jpg"
}

scenario_push_prefix_mismatch() {
    seed source workstation target-site
    local status=0
    pull_workstation_real --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    status=0
    cli workstation /work push --silent || status=$?
    expect_fail "push stops" "$status"
    expect_output "the push target uses the table prefix wp_, but the local database uses abc_"
    expect_no_table target abc_options
    expect_no_path target /var/www/site/.maintenance
    expect_eq "target site untouched" "$(option target wp_ blogname)" "WPSB E2E Previous Target"
}

scenario_push_after_skip_import() {
    seed source workstation target-config
    local status=0
    pull_workstation_real --skip-files || status=$?
    sql workstation "INSERT INTO abc_options (option_name, option_value, autoload) VALUES ('wpsb_e2e_marker', 'from the workstation', 'no')"
    pull_workstation_real --skip-files --skip-import || status=$?
    expect_ok "pull and pull --skip-import succeed" "$status"
    status=0
    cli workstation /work push --silent --skip-files || status=$?
    expect_ok "push succeeds" "$status"
    expect_eq "target got the local database, not the downloaded dump" \
        "$(option target abc_ wpsb_e2e_marker)" "from the workstation"
}

scenario_push_refuses_pseudonyms() {
    seed source workstation target-site
    local status=0
    pull_workstation --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    status=0
    cli workstation /work push --silent --skip-files || status=$?
    expect_fail "push stops" "$status"
    expect_output "the local database holds pseudonyms"
    expect_eq "target site untouched" "$(option target wp_ blogname)" "WPSB E2E Previous Target"
    # With the override, the next safety check is what stops this particular push.
    status=0
    cli workstation /work push --silent --skip-files --allow-pseudonymized-push || status=$?
    expect_no_output "the local database holds pseudonyms"
    expect_output "the push target uses the table prefix"
}

clone_on_target() {
    in_machine target mkdir -p /home/site/clone
    cli target /home/site/clone clone --silent --destination wpsb-source --remote-path /var/www/site \
        --local-wp-path /var/www/site --db-host db --db-name target --db-user target --db-password target "$@"
}

scenario_clone_existing_site() {
    seed source
    SEED_PREFIX=old_ seed target-site
    local status=0
    clone_on_target || status=$?
    expect_ok "clone succeeds" "$status"
    expect_output "Keeping the source site URL"
    expect_table target abc_options
    expect_no_table target old_options
    expect_table target other_app_sessions
    expect_eq "home stays the source URL" "$(option target abc_ home)" https://source.wpsb.test
    expect_eq "wp-config.php uses the source prefix" \
        "$(in_machine target wp --path=/var/www/site config get table_prefix)" abc_
    local slug
    for slug in $BLOCKED_SAMPLE; do
        expect_path target "/var/www/site/wp-content/plugins/$slug"
    done
}

scenario_clone_db_prefix() {
    seed source target
    local status=0
    clone_on_target --db-prefix new_ || status=$?
    expect_ok "clone succeeds" "$status"
    expect_table target new_options
    expect_no_table target abc_options
    expect_eq "user_roles option renamed" \
        "$(sql target "SELECT COUNT(*) FROM new_options WHERE option_name = 'new_user_roles'")" 1
    expect_eq "capabilities meta key renamed" \
        "$(sql target "SELECT COUNT(*) FROM new_usermeta WHERE meta_key = 'new_capabilities'")" 1
    expect_eq "wp-config.php uses the new prefix" \
        "$(in_machine target wp --path=/var/www/site config get table_prefix)" new_
}

scenario_clone_foreign_table() {
    seed source target
    sql target "CREATE TABLE abc_wpsb_log (id INT PRIMARY KEY)"
    local status=0
    clone_on_target || status=$?
    expect_fail "clone stops" "$status"
    expect_output "which does not belong"
    expect_no_table target abc_options
}

# --- pseudonymization -----------------------------------------------------------

# Everything the fixtures plant as personal data carries one of these.
LEAK_PATTERN='canary|203\.0\.113\.|realmail\.test|555012[0-9]|0532 0130|4111 1111|2001:4860'

# Lists the tables of a database holding planted personal data, by looking at the
# real dump rather than through WordPress.
leaking_tables() { # database
    local table found="" hits
    for table in $(tables "$1"); do
        # Not grep -q: it closes the pipe early, which pipefail reports as no match.
        hits=$(compose exec -T db mariadb-dump -uroot -proot --skip-extended-insert "$1" "$table" | grep -ciE "$LEAK_PATTERN" || true)
        [ "$hits" = 0 ] || found="$found $table"
    done
    printf '%s' "${found# }"
}

expect_no_leaks() { # database [expected leftover tables]
    expect_eq "no planted personal data in $1" "$(leaking_tables "$1")" "${2:-}"
}

# Proves the fixture really challenges the filter: a table that holds no planted
# data on the source would pass the leak check without the rule doing anything.
expect_source_holds() { # table...
    local holding table
    holding=" $(leaking_tables source) "
    for table in "$@"; do
        case "$holding" in
            *" $table "*) pass "the source holds planted data in $table" ;;
            *) fail "the source holds planted data in $table" "it holds some only in:$holding" ;;
        esac
    done
}

source_checksums() {
    local table
    for table in $(tables source); do
        sql source "CHECKSUM TABLE \`$table\`"
    done
}

expect_source_clean_after_pull() { # checksums before
    expect_eq "the source database is unchanged" "$(source_checksums)" "$1"
    expect_eq "no transfer files left on the source" \
        "$(in_machine source sh -c 'ls /tmp | grep -c "^ddev-" || true')" 0
}

# A pull removes its dump after the import, so this pulls one that stays.
expect_downloaded_dump_clean() { # pull arguments...
    local status=0 hits
    pull_workstation --skip-files --skip-import "$@" || status=$?
    expect_ok "pull --skip-import succeeds" "$status"
    expect_path workstation /work/.wp-ssh/.downloads/db.sql.gz
    hits=$(in_machine workstation sh -c "gzip -dc /work/.wp-ssh/.downloads/db.sql.gz | grep -ciE '$LEAK_PATTERN' || true")
    expect_eq "the dump on this machine holds no planted personal data" "$hits" 0
    # Proves the search above can find something: the real dump is there and readable.
    expect_eq "the dump holds the pseudonyms instead" \
        "$(in_machine workstation sh -c "gzip -dc /work/.wp-ssh/.downloads/db.sql.gz | grep -c 'user-2@example.invalid' | grep -vc '^0$' || true")" 1
    expect_no_path workstation /work/.wp-ssh/.downloads/db.sql.gz.partial
}

# What the scan and the column names leave behind, and what they must not touch.
expect_free_text_replaced() { # database
    local note
    note=$(sql "$1" "SELECT body FROM abc_wpsb_notes WHERE id = 1")
    case "$note" in
        "Call User 2 at +00 000 0000000 or +00 000 0000000, from 192.0.2.1 or 2001:db8::1. IBAN XX00REDACTED, card 0000-0000-0000-0000, address guest-"*"@example.invalid. WooCommerce 8.6.1.0 stays.")
            pass "free text holds placeholders only" ;;
        *) fail "free text holds placeholders only" "$note" ;;
    esac
    expect_eq "a datetime column stays" "$(sql "$1" "SELECT created FROM abc_wpsb_notes WHERE id = 1")" "2026-01-01 10:00:00"
    expect_eq "a plugin's phone column gets a placeholder" "$(sql "$1" "SELECT phone FROM abc_wpsb_crm_contacts WHERE id = 1")" "+00 000 0000000"
    expect_eq "its birth date too" "$(sql "$1" "SELECT date_of_birth FROM abc_wpsb_crm_contacts WHERE id = 1")" 1970-01-01
    expect_eq "a label about a phone stays" "$(sql "$1" "SELECT phone_label FROM abc_wpsb_crm_contacts WHERE id = 1")" Telefon
    expect_eq "a form's phone field gets a placeholder" "$(sql "$1" "SELECT meta_value FROM abc_wpsb_form_entries WHERE id = 1")" "+00 000 0000000"
    expect_eq "a form's other field stays" "$(sql "$1" "SELECT meta_value FROM abc_wpsb_form_entries WHERE id = 3")" blue
    expect_eq "a name in lower case with an odd gap, in a table before its owner's" \
        "$(sql "$1" "SELECT body FROM abc_wpsb_aaa_log WHERE id = 1 AND body LIKE 'Guest % and Guest % called'" | wc -l | tr -d ' ')" 1
    expect_eq "a message signed by the row's own person" \
        "$(sql "$1" "SELECT message FROM abc_wpsb_tickets WHERE id = 1 AND message LIKE 'Thanks, Guest %'" | wc -l | tr -d ' ')" 1
    expect_eq "an article number shaped like a phone number stays" \
        "$(sql "$1" "SELECT meta_value FROM abc_postmeta WHERE meta_key = '_sku' AND meta_value = '0123-456789'" | sort -u)" 0123-456789
    expect_eq "a slug shaped like a phone number stays" \
        "$(sql "$1" "SELECT post_name FROM abc_posts WHERE post_title = 'Protected product'")" 0170-5551234
    expect_eq "a brand keeps its name in a product text, though a commenter shares it" \
        "$(sql "$1" "SELECT post_content FROM abc_posts WHERE post_title = 'Protected product'")" "Worn by Protectedbrand Label since 1970."
    expect_eq "while the commenter of that name gets a pseudonym" \
        "$(sql "$1" "SELECT COUNT(*) FROM abc_comments WHERE comment_author = 'Protectedbrand Label'")" 0
}

COMMON_SHOP_TABLES=(abc_wpsb_aaa_log abc_wpsb_tickets abc_wpsb_notes abc_wpsb_form_entries abc_wpsb_crm_contacts abc_users abc_usermeta abc_comments abc_options abc_posts abc_postmeta abc_woocommerce_sessions abc_woocommerce_payment_tokens abc_woocommerce_payment_tokenmeta abc_woocommerce_log abc_woocommerce_api_keys abc_woocommerce_downloadable_product_permissions abc_wc_download_log abc_wc_customer_lookup abc_edd_customers abc_edd_customer_addresses abc_edd_customer_email_addresses abc_edd_orders abc_edd_order_addresses abc_edd_ordermeta abc_edd_customermeta abc_edd_order_transactions abc_edd_logs_file_downloads abc_edd_notes)

scenario_pseudonymize_shop() {
    seed source-shop workstation
    expect_source_holds "${COMMON_SHOP_TABLES[@]}" abc_wc_orders abc_wc_order_addresses abc_wc_orders_meta
    local before status=0
    before=$(source_checksums)
    pull_workstation || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "Pull source database downloaded and pseudonymized"
    expect_output "Personal data was replaced in tables no pseudonymization rule covers"
    expect_output "abc_wpsb_crm_contacts ("

    expect_no_leaks workstation
    expect_free_text_replaced workstation
    expect_source_clean_after_pull "$before"
    expect_eq "the marker that stops a push is set" \
        "$(option workstation abc_ wp_ssh_bridge_pseudonymized | cut -c1-2)" 20

    # One person keeps one pseudonym across WordPress, WooCommerce, and EDD.
    local anna=user-2@example.invalid
    expect_eq "the user's address" "$(sql workstation "SELECT user_email FROM abc_users WHERE ID = 2")" "$anna"
    expect_eq "their customer record" "$(sql workstation "SELECT DISTINCT email FROM abc_wc_customer_lookup WHERE user_id = 2")" "$anna"
    expect_eq "their orders, including a guest order under the same address in other case" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_wc_orders WHERE billing_email = '$anna'")" 2
    expect_eq "their comment" "$(sql workstation "SELECT DISTINCT comment_author_email FROM abc_comments WHERE user_id = 2")" "$anna"
    expect_eq "their EDD customer" "$(sql workstation "SELECT email FROM abc_edd_customers WHERE user_id = 2")" "$anna"
    expect_eq "a guest's two orders share one pseudonym" \
        "$(sql workstation "SELECT COUNT(DISTINCT billing_email), COUNT(*) FROM abc_wc_orders WHERE billing_email LIKE 'guest-%'" | tr '\t' ' ')" "1 2"
    expect_eq "the guest's addresses follow their order" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_wc_order_addresses a JOIN abc_wc_orders o ON o.id = a.order_id WHERE o.billing_email LIKE 'guest-%' AND CONCAT('guest-', a.last_name, '@example.invalid') = o.billing_email")" 4

    # What a developer needs stays.
    expect_eq "order totals survive" "$(sql workstation "SELECT SUM(total_amount) FROM abc_wc_orders")" \
        "$(sql source "SELECT SUM(total_amount) FROM abc_wc_orders")"
    expect_eq "countries survive" "$(sql workstation "SELECT DISTINCT country FROM abc_wc_order_addresses")" DE
    expect_eq "products survive" "$(sql workstation "SELECT post_title FROM abc_posts WHERE post_type = 'product' LIMIT 1")" "WPSB E2E Product"
    expect_eq "a serialized option with an address stays readable" \
        "$(site_wp workstation option pluck wpsb_e2e_serialized contact | cut -d@ -f2)" example.invalid

    # The real plugins read the rewritten data through their own APIs.
    expect_eq "WooCommerce still reads its orders" \
        "$(site_wp workstation eval 'echo count(wc_get_orders(array("limit" => -1, "type" => "shop_order")));')" 4
    expect_eq "WooCommerce finds them by the pseudonym" \
        "$(site_wp workstation eval 'echo count(wc_get_orders(array("limit" => -1, "billing_email" => "user-2@example.invalid")));')" 2
    # shellcheck disable=SC2016 # PHP code, for WP-CLI to evaluate.
    expect_eq "WooCommerce reads the customer" \
        "$(site_wp workstation eval '$c = new WC_Customer(2); echo $c->get_billing_email(), " ", $c->get_billing_country();')" "$anna DE"
    expect_eq "EDD reads its customer" \
        "$(site_wp workstation eval 'echo edd_get_customer_by("email", "user-2@example.invalid")->user_id;')" 2
    expect_eq "webhooks cannot fire from the copy" "$(sql workstation "SELECT DISTINCT status FROM abc_wc_webhooks")" disabled
    expect_eq "nobody can log in with a production password" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_users WHERE user_pass <> '!pseudonymized'")" 0

    expect_downloaded_dump_clean
    expect_source_clean_after_pull "$before"
}

scenario_pseudonymize_shop_legacy_orders() {
    SEED_ORDERS=legacy seed source-shop workstation
    expect_source_holds "${COMMON_SHOP_TABLES[@]}"
    expect_eq "the source really keeps its orders in postmeta" \
        "$(sql source "SELECT COUNT(*) FROM abc_postmeta WHERE meta_key = '_billing_email'")" 4
    local status=0
    pull_workstation --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    expect_no_leaks workstation
    expect_eq "the registered customer's order follows their address" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_postmeta WHERE meta_key = '_billing_email' AND meta_value = 'user-2@example.invalid'")" 2
    expect_eq "the customer link survives" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_postmeta WHERE meta_key = '_customer_user' AND meta_value = '2'")" 1
}

scenario_pseudonymize_hardened_host() {
    seed source-shop workstation
    local status=0
    pull_workstation --skip-files --destination wpsb-legacy || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "PHP function compatibility enabled"
    expect_output "MariaDB client compatibility enabled"
    expect_no_leaks workstation
    expect_downloaded_dump_clean --destination wpsb-legacy
}

scenario_pseudonymize_keep_users() {
    seed source workstation
    printf 'pseudonymize_keep_user_ids: "1"\n' | in_machine workstation sh -c 'cat >> /work/.wp-ssh.yaml'
    sql source "INSERT INTO abc_users (ID, user_login, user_pass, user_nicename, user_email, display_name) VALUES (2, 'canary', 'x', 'canary', 'canary@realmail.test', 'Canary')"
    local status=0
    pull_workstation --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    expect_eq "the kept account keeps its login" "$(sql workstation "SELECT user_login FROM abc_users WHERE ID = 1")" admin
    expect_eq "its password still works" \
        "$(site_wp workstation user check-password admin wpsb-e2e-admin > /dev/null 2>&1; echo $?)" 0
    expect_eq "everyone else is pseudonymized" "$(sql workstation "SELECT user_login FROM abc_users WHERE ID = 2")" user-2
    expect_no_leaks workstation
}

scenario_pseudonymize_project_rules() {
    seed source-shop workstation
    in_machine workstation sh -c 'cat >> /work/.wp-ssh.yaml' <<'YAML'
pseudonymize_rules:
  - table: wpsb_crm_contacts
    columns: "email=email,full_name=full_name"
YAML
    local status=0
    pull_workstation --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    expect_no_output "abc_wpsb_crm_contacts ("
    expect_no_leaks workstation
    expect_eq "the contact is merged with the user of the same address" \
        "$(sql workstation "SELECT email FROM abc_wpsb_crm_contacts WHERE id = 1")" user-2@example.invalid
}

scenario_pseudonymize_multisite() {
    seed source-multisite workstation
    expect_source_holds abc_users abc_usermeta abc_sitemeta abc_signups abc_registration_log abc_2_comments abc_2_options
    local status=0
    pull_workstation --skip-files --db-reset none || status=$?
    expect_ok "pull succeeds" "$status"
    expect_no_leaks workstation
    expect_eq "network domains are local" "$(sql workstation "SELECT COUNT(*) FROM abc_blogs WHERE domain LIKE '%source.wpsb.test%'")" 0
    expect_eq "no source URL left on the subsite" "$(url_rows workstation abc_2_ source.wpsb.test)" 0
    local id
    id=$(sql source "SELECT ID FROM abc_users WHERE user_login = 'canarynetwork'")
    expect_eq "super admins follow the renamed logins" \
        "$(sql workstation "SELECT meta_value FROM abc_sitemeta WHERE meta_key = 'site_admins'" | grep -c "user-$id")" 1
    expect_eq "a subsite comment follows its author" \
        "$(sql workstation "SELECT comment_author_email FROM abc_2_comments WHERE user_id = $id")" "user-$id@example.invalid"
}

scenario_pseudonymize_fails_closed() {
    seed source workstation
    sql source "RENAME TABLE abc_users TO abc_members"
    local status=0
    pull_workstation --skip-files || status=$?
    expect_fail "pull stops" "$status"
    expect_output "the export must start with abc_users"
    expect_table workstation wp_options
    expect_no_table workstation abc_options
    expect_no_path workstation /work/.wp-ssh/.downloads/db.sql.gz
    expect_eq "no transfer files left on the source" \
        "$(in_machine source sh -c 'ls /tmp | grep -c "^ddev-" || true')" 0
    sql source "RENAME TABLE abc_members TO abc_users"
}

scenario_pseudonymize_skip() {
    seed source workstation
    local status=0
    pull_workstation --skip-files --skip-pseudonymize || status=$?
    expect_fail "without a terminal, real data is refused" "$status"
    expect_output "needs a person to confirm"
    expect_no_path workstation /work/.wp-ssh/.downloads/db.sql.gz
    status=0
    pull_workstation_real --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "this pull transfers real personal data"
    expect_eq "the real address arrives" \
        "$(sql workstation "SELECT user_email FROM abc_users WHERE ID = 1")" admin@example.test
    expect_eq "no marker is set" "$(option workstation abc_ wp_ssh_bridge_pseudonymized)" ""
}

scenario_pseudonymize_clone() {
    seed source-shop target
    in_machine source sh -c 'cd /var/www/site && printf x > .env && printf x > wp-config.php.bak && printf x > old-dump.sql'
    local status=0
    clone_on_target || status=$?
    expect_ok "clone succeeds" "$status"
    expect_eq "a clone keeps real customers by default" \
        "$(sql target "SELECT user_email FROM abc_users WHERE ID = 2")" canary-anna@realmail.test
    expect_no_output "pseudonymized"
    expect_path target /var/www/site/.env
    expect_path target /var/www/site/wp-config.php.bak
    expect_path target /var/www/site/old-dump.sql
    expect_eq "a clone needs no confirmation and keeps the real password hashes" \
        "$(sql target "SELECT COUNT(*) FROM abc_users WHERE user_pass = '!pseudonymized'")" 0
}

# Whether WordPress accepts a login; prints 0 when it does.
login_status() { # site login password
    site_wp "$1" user check-password "$2" "$3" > /dev/null 2>&1 && echo 0 || echo "$?"
}

scenario_local_admin() {
    seed source workstation target-config
    local status=0
    pull_workstation --skip-files || status=$?
    expect_ok "pull succeeds" "$status"
    expect_eq "standalone mode creates no account by default" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_users WHERE user_login = 'admin'")" 0

    status=0
    pull_workstation --local-admin admin:admin || status=$?
    expect_ok "pull with --local-admin succeeds" "$status"
    expect_output "Local administrator admin created"
    expect_eq "WordPress accepts admin / admin" "$(login_status workstation admin admin)" 0
    expect_eq "the account is an administrator" "$(site_wp workstation user get admin --field=roles)" administrator
    expect_eq "the source's account keeps its pseudonym" \
        "$(sql workstation "SELECT user_login FROM abc_users WHERE ID = 1")" user-1

    status=0
    cli workstation /work push --silent --allow-pseudonymized-push || status=$?
    expect_ok "push of the pseudonymized copy succeeds" "$status"
    expect_eq "the account's password is locked on the target" \
        "$(sql target "SELECT user_pass FROM abc_users WHERE user_login = 'admin'")" '!pseudonymized'
    expect_eq "WordPress on the target rejects admin / admin" "$(login_status target admin admin)" 1
    expect_eq "the target carries no local administrator option" "$(option target abc_ wp_ssh_bridge_local_admin)" ""
    expect_eq "the local login still works" "$(login_status workstation admin admin)" 0

    printf 'pseudonymize_keep_user_ids: "1"\n' | in_machine workstation sh -c 'cat >> /work/.wp-ssh.yaml'
    status=0
    pull_workstation --skip-files --local-admin admin:admin || status=$?
    expect_ok "pull with a kept account of the same name succeeds" "$status"
    expect_output "an account named admin already exists"
    expect_eq "the kept account keeps its password" "$(login_status workstation admin wpsb-e2e-admin)" 0

    status=0
    pull_workstation_real --skip-files --local-admin dev:dev || status=$?
    expect_ok "pull of real data succeeds" "$status"
    expect_eq "real data gets no local administrator" \
        "$(sql workstation "SELECT COUNT(*) FROM abc_users WHERE user_login = 'dev'")" 0
}

scenario_local_admin_multisite() {
    seed source-multisite workstation
    in_machine workstation wp --path=/work/public --quiet config set MULTISITE true --raw
    local status=0
    pull_workstation --skip-files --db-reset none --local-admin admin:admin || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "Local administrator admin created"
    expect_eq "the account is a super admin" \
        "$(sql workstation "SELECT meta_value FROM abc_sitemeta WHERE meta_key = 'site_admins'" | grep -c '"admin"')" 1
}

# --- multisite ------------------------------------------------------------------

# What each site of a network answers over HTTP, as "status name home" per URL.
network_answers() { # machine wordpress-root host/path...
    local machine=$1 root=$2
    shift 2
    # shellcheck disable=SC2016 # Expanded in the container.
    in_machine "$machine" sh -c '
        root=$1; shift
        php -S 127.0.0.1:8099 -t "$root" > /dev/null 2>&1 &
        server=$!
        sleep 1
        for url in "$@"; do
            curl -s -o /tmp/wpsb-answer -w "%{http_code} " -H "Host: ${url%%/*}" "http://127.0.0.1:8099/${url#*/}?rest_route=/"
            php -r "\$site = json_decode(file_get_contents(\"/tmp/wpsb-answer\"), true); echo \$site[\"name\"] ?? \"-\", \" \", preg_replace(\"#^https?://#\", \"\", \$site[\"home\"] ?? \"-\"), PHP_EOL;"
        done
        kill "$server"' sh "$root" "$@"
}

# Checks each of the five sites by itself: where the network tables say it lives, its home,
# and the URL in its post, its serialized option, and its unique column. Schemes are left
# out, because DDEV may serve HTTP only.
expect_network() { # database prefix main-host third-host
    local id=0 site prefix data
    for site in "$3" "$3/second" "$4" "shop.$3" "$3/fifth"; do
        id=$((id + 1))
        prefix=$2
        [ "$id" = 1 ] || prefix="$2${id}_"
        data=$(sql "$1" "SELECT CONCAT_WS(' ', (SELECT TRIM(TRAILING '/' FROM CONCAT(domain, path)) FROM ${2}blogs WHERE blog_id = $id), (SELECT option_value FROM ${prefix}options WHERE option_name = 'home'), (SELECT option_value FROM ${prefix}options WHERE option_name = 'siteurl'), (SELECT post_content FROM ${prefix}posts WHERE post_title = 'Network links'), (SELECT url FROM ${prefix}wpsb_links))" | sed 's#https\{0,1\}://##g')
        expect_eq "site $id lives at $site" "$data" "$site $site $site $site/about/ $site/unique/"
        # shellcheck disable=SC2016 # PHP code, for WP-CLI to evaluate.
        data=$(site_wp "$1" --url="$site" eval '$data = get_option("wpsb_e2e_network"); echo $data["url"], " ", json_decode($data["json"], true)["url"], " ", unserialize($data["nested"])["url"];' 2> /dev/null | sed 's#https\{0,1\}://##g')
        expect_eq "site $id reads its serialized data" "$data" "$site/ü $site/json/ $site/nested/"
        expect_set "site $id rebuilt its page builder CSS" "$(option "$1" "$prefix" wpsb_e2e_elementor_flushed)"
        data=$(option "$1" "$prefix" wpsb_e2e_breakdance_cleared)
        if [ "$id" = 2 ]; then
            expect_set "site 2 rebuilt the CSS of the builder only it runs" "$data"
        else
            expect_eq "site $id does not run that builder" "$data" ""
        fi
    done
    expect_eq "the network lives at $3" "$(sql "$1" "SELECT CONCAT(domain, path) FROM ${2}site")" "$3/"
}

expect_network_answers() { # machine wordpress-root main-host third-host
    expect_eq "every site answers with its own name and URL" \
        "$(network_answers "$1" "$2" "$3/" "$3/second/" "$4/" "shop.$3/" "$3/fifth/")" \
        "200 WPSB E2E Source $3
200 Second $3/second
200 Third $4
200 Shop shop.$3
200 Fifth $3/fifth"
}

# Without --clone-images, every site gets stand-ins of its own next to its real logo.
expect_network_stand_ins() { # machine wordpress-root
    local id directory own
    for id in 1 2 3 4 5; do
        directory="$2/wp-content/uploads/2026/09"
        own=1600x900
        if [ "$id" != 1 ]; then
            directory="$2/wp-content/uploads/sites/$id/2026/09"
            own="site-$id-1600x900"
        fi
        expect_eq "site $id has a stand-in of its own" \
            "$(media_file "$1" "$directory" wpsb-photo.png) $(in_machine "$1" readlink "$directory/wpsb-photo.png" | sed 's#.*/##; s/-[123]\.png$//')" "link to 1600x900 $own"
        expect_eq "site $id has its real logo" "$(media_file "$1" "$directory" wpsb-logo.png)" real
    done
}

expect_network_uploads() { # machine wordpress-root
    local id
    expect_path "$1" "$2/wp-content/uploads/2026/09/source-1.jpg"
    for id in 2 3 4 5; do
        expect_path "$1" "$2/wp-content/uploads/sites/$id/2026/09/source-$id.jpg"
    done
}

expect_local_super_admin() { # site main-host third-host
    local url
    expect_eq "WordPress accepts admin / admin" "$(login_status "$1" admin admin)" 0
    for url in "$2" "$2/second" "$3" "shop.$2" "$2/fifth"; do
        expect_eq "the local administrator manages $url" \
            "$(site_wp "$1" --url="$url" eval 'echo (int) user_can(get_user_by("login", "admin"), "manage_options"), (int) user_can(get_user_by("login", "admin"), "manage_network");')" 11
    done
}

multisite_pull() { # cli flags...
    # The first pull meets network constants, but the database of a single site.
    seed source-network workstation-network
    local status=0 root=/work/public
    pull_workstation --local-admin admin:admin "$@" || status=$?
    expect_ok "pull succeeds" "$status"
    expect_output "WordPress URLs replaced in the database export"
    expect_output "Local maintenance mode disabled"
    expect_no_path workstation "$root/.maintenance"
    expect_network workstation abc_ workstation.wpsb.test third-local.test
    expect_network_answers workstation "$root" workstation.wpsb.test third-local.test
    expect_local_super_admin workstation workstation.wpsb.test third-local.test
    expect_network_stand_ins workstation "$root"

    # The next one replaces a network, and brings the uploads of every site.
    status=0
    pull_workstation --local-admin admin:admin --clone-images "$@" || status=$?
    expect_ok "a second pull succeeds" "$status"
    expect_network workstation abc_ workstation.wpsb.test third-local.test
    expect_network_uploads workstation "$root"
    expect_eq "a subsite's photo replaces its stand-in" \
        "$(media_file workstation "$root/wp-content/uploads/sites/3/2026/09" wpsb-photo.png)" real
}

scenario_multisite_pull() { multisite_pull; }
scenario_multisite_pull_scp() { multisite_pull --force-scp; }

multisite_push() { # rsync|scp
    seed source-network workstation-network target-network
    local status=0 site=/var/www/site uploads flags=()
    [ "$1" = rsync ] || flags=(--force-scp)
    pull_workstation --local-admin admin:admin ${flags[@]+"${flags[@]}"} || status=$?
    expect_ok "pull succeeds" "$status"
    in_machine workstation sh -c 'cd /work/public/wp-content && mkdir -p uploads/sites/2/2026/12 && printf y > uploads/sites/2/2026/12/new.jpg'

    # Stops between the import and the URL replacement, where WP-CLI cannot load the network.
    in_machine workstation sh -c 'cd /work/public/wp-content && printf y > unreadable.txt && chmod 000 unreadable.txt'
    status=0
    cli workstation /work push --silent --allow-pseudonymized-push ${flags[@]+"${flags[@]}"} || status=$?
    expect_fail "a push that cannot read a local file stops" "$status"
    expect_output "Push target database imported"
    expect_no_path target "$site/.maintenance"
    in_machine workstation rm -f /work/public/wp-content/unreadable.txt

    status=0
    cli workstation /work push --silent --allow-pseudonymized-push ${flags[@]+"${flags[@]}"} || status=$?
    expect_ok "the next push succeeds" "$status"
    expect_output "Remote maintenance mode enabled"
    expect_output "Remote maintenance mode disabled"
    expect_no_path target "$site/.maintenance"
    expect_network target abc_ target.wpsb.test third-target.test
    expect_network_answers target "$site" target.wpsb.test third-target.test
    expect_eq "the local administrator is locked on the target" \
        "$(sql target "SELECT user_pass FROM abc_users WHERE user_login = 'admin'")" '!pseudonymized'
    for uploads in uploads uploads/sites/2 uploads/sites/3; do
        expect_path target "$site/wp-content/$uploads/2026/01/target.jpg"
    done
    expect_path target "$site/wp-content/uploads/sites/2/2026/12/new.jpg"
    expect_no_path target "$site/wp-content/uploads/sites/2/2026/09/wpsb-photo.png"

    # With the real uploads of every site here, a push mirrors them.
    status=0
    pull_workstation --skip-db --clone-images ${flags[@]+"${flags[@]}"} || status=$?
    expect_ok "pull of the uploads succeeds" "$status"
    status=0
    cli workstation /work push --silent --skip-db --clone-images ${flags[@]+"${flags[@]}"} || status=$?
    expect_ok "file push with --clone-images succeeds" "$status"
    for uploads in uploads/sites/2 uploads/sites/3; do
        if [ "$1" = rsync ]; then
            expect_no_path target "$site/wp-content/$uploads/2026/01/target.jpg"
        else
            expect_path target "$site/wp-content/$uploads/2026/01/target.jpg"
        fi
    done
    expect_network_uploads target "$site"
}

scenario_multisite_push() { multisite_push rsync; }
scenario_multisite_push_scp() { multisite_push scp; }

multisite_clone() { # prefix cli flags...
    local prefix=$1 status=0 site=/var/www/site
    shift
    seed source-network target-network
    clone_on_target --local-url https://target.wpsb.test "$@" || status=$?
    expect_ok "clone succeeds" "$status"
    expect_no_path target "$site/.maintenance"
    # Without a mapping, the site on its own domain keeps it.
    expect_network target "$prefix" target.wpsb.test third.wpsb.test
    expect_network_answers target "$site" target.wpsb.test third.wpsb.test
    expect_network_uploads target "$site"
}

scenario_multisite_clone() {
    multisite_clone abc_
    expect_output "Local maintenance mode disabled"
}
scenario_multisite_clone_scp() { multisite_clone new_ --force-scp --db-prefix new_; }

# DDEV takes the source's wp-config.php on every pull, so from the second pull on it names the
# source's domain while the database holds the local one.
scenario_ddev_multisite() {
    seed source-network
    ddev_ensure
    ddev_reset
    local status=0 host third
    host=$(ddev_url | sed 's#^https\{0,1\}://##')
    third="third-$host"
    printf 'pull_domain_replacements:\n  - old: "third.wpsb.test"\n    new: "%s"\n' "$third" >> "$DDEV_DIR/.ddev/wp-ssh.yaml"
    local_run "$DDEV_DIR" wp-ssh-bridge pull --silent -y || status=$?
    expect_ok "pull succeeds" "$status"
    expect_network ddev abc_ "$host" "$third"
    expect_local_super_admin ddev "$host" "$third"

    status=0
    local_run "$DDEV_DIR" wp-ssh-bridge pull --silent -y || status=$?
    expect_ok "a second pull succeeds" "$status"
    expect_output "Local maintenance mode enabled"
    expect_output "Local maintenance mode disabled"
    expect_no_path local "$DDEV_DIR/.maintenance"
    expect_network ddev abc_ "$host" "$third"

    status=0
    local_run "$DDEV_DIR" ddev pull wp-ssh -y || status=$?
    expect_ok "ddev pull succeeds" "$status"
    expect_network ddev abc_ "$host" "$third"
    expect_local_super_admin ddev "$host" "$third"
    source_config > "$DDEV_DIR/.ddev/wp-ssh.yaml"
}

# The checks a pull into a DDEV or wp-env project must pass: installation-only
# export, the database emptied of everything else (db_reset database), URLs
# moved to the project, the blocked plugin kept out, the cache rebuilt.
expect_project_pull() { # project wordpress-root local-url
    expect_table "$1" abc_options
    expect_table "$1" abc_wpsb_log
    expect_no_table "$1" abc_shop_options
    expect_no_table "$1" other_app_sessions
    expect_no_table "$1" zz_local_only
    expect_no_table "$1" wp_options
    expect_eq "home in the database is the project URL" "$(option "$1" abc_ home)" "$3"
    expect_eq "no source URL left in options and posts" "$(url_rows "$1" abc_ source.wpsb.test)" 0
    expect_eq "users arrive pseudonymized" "$(sql "$1" "SELECT user_email FROM abc_users WHERE ID = 1")" user-1@example.invalid
    expect_eq "WordPress accepts admin / admin" "$(login_status "$1" admin admin)" 0
    expect_blocked_plugins_cleaned "$1" local "$2"
    expect_path local "$2/wp-content/mu-plugins/wpsb-e2e-page-builders.php"
    expect_set "Elementor stand-in ran" "$(option "$1" abc_ wpsb_e2e_elementor_flushed)"
    expect_eq "the web server follows the link to a stand-in" \
        "$(curl --silent --insecure --location "$3/wp-content/uploads/2026/09/wpsb-photo.png" | head -c 24 | od -An -tu1 -j16 | tr -s ' ')" " 0 0 6 64 0 0 3 132"
}

scenario_ddev_pull() {
    seed source
    ddev_ensure
    ddev_reset
    write_plugin_stub "$DDEV_DIR" wp-mail-smtp
    local status=0
    local_run "$DDEV_DIR" wp-ssh-bridge pull --silent -y || status=$?
    expect_ok "pull succeeds" "$status"
    expect_project_pull ddev "$DDEV_DIR" "$(ddev_url)"
    if grep -q "wp-config-ddev.php" "$DDEV_DIR/wp-config.php" 2> /dev/null; then
        pass "wp-config.php includes wp-config-ddev.php"
    else
        fail "wp-config.php includes wp-config-ddev.php" "not found"
    fi
    expect_no_source_secrets "$DDEV_DIR/wp-config.php"
}

# The source's wp-config.php holds these, so none may reach this machine.
expect_no_source_secrets() { # file
    local source_password source_salt
    source_password=$(in_machine source wp --path=/var/www/site config get DB_PASSWORD 2> /dev/null)
    source_salt=$(in_machine source wp --path=/var/www/site config get AUTH_KEY 2> /dev/null)
    expect_set "the source has a database password to protect" "$source_password"
    if grep -qF -e "'$source_password'" -e "$source_salt" "$1" 2> /dev/null; then
        fail "the source's credentials stay out of wp-config.php" "found in $1"
    else
        pass "the source's credentials stay out of wp-config.php"
    fi
}

scenario_ddev_native_pull() {
    seed source
    ddev_ensure
    ddev_reset
    write_plugin_stub "$DDEV_DIR" wp-mail-smtp
    local status=0
    local_run "$DDEV_DIR" wp-ssh-bridge provider install || status=$?
    local_run "$DDEV_DIR" ddev pull wp-ssh -y || status=$?
    expect_ok "provider install and ddev pull succeed" "$status"
    expect_project_pull ddev "$DDEV_DIR" "$(ddev_url)"
}

scenario_wp_env_pull() {
    seed source
    wpenv_ensure
    wpenv_reset
    write_plugin_stub "$(wpenv_root)" cloudflare
    local status=0
    local_run "$WPENV_DIR" wp-ssh-bridge pull --silent || status=$?
    expect_ok "pull succeeds" "$status"
    expect_project_pull wp-env "$(wpenv_root)" "http://localhost:$WPENV_PORT"
}

# --- runner ---------------------------------------------------------------------

cmd_test() {
    if [ "${1:-}" = --list ]; then
        local suite members name
        for suite in containers ddev wp-env; do
            printf '%s\n' "$suite"
            case "$suite" in
                containers) members=$SUITE_CONTAINERS ;;
                ddev) members=$SUITE_DDEV ;;
                wp-env) members=$SUITE_WPENV ;;
            esac
            for name in $members; do printf '  %-24s %s\n' "$name" "$(describe_scenario "$name")"; done
        done
        return
    fi
    local selected="" name failed=""
    [ $# -gt 0 ] || set -- containers
    for name in "$@"; do
        case "$name" in
            containers) selected="$selected $SUITE_CONTAINERS" ;;
            ddev) selected="$selected $SUITE_DDEV" ;;
            wp-env) selected="$selected $SUITE_WPENV" ;;
            all) selected="$selected $SCENARIOS" ;;
            *) selected="$selected $name" ;;
        esac
    done
    for name in $selected; do
        case " $SCENARIOS " in *" $name "*) ;; *) die "unknown scenario: $name (see test --list)" ;; esac
    done
    prepare
    : > "$LAST_LOG"
    for name in $selected; do
        printf '\n\033[1m%s\033[0m — %s\n' "$name" "$(describe_scenario "$name")"
        local before=$FAILED_CHECKS
        "scenario_$(printf '%s' "$name" | tr '-' '_')"
        [ "$FAILED_CHECKS" -eq "$before" ] || failed="$failed $name"
    done
    printf '\n'
    if [ -n "$failed" ]; then
        printf '\033[31m%s failed check(s) in:%s\033[0m\nCLI output: %s\n' "$FAILED_CHECKS" "$failed" "$LAST_LOG"
        return 1
    fi
    printf '\033[32mAll scenarios passed.\033[0m\n'
}
