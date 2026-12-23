<?php
/**
 * Plugin Name: wp-ssh-bridge E2E subsite page builder
 * Description: Stands in for Breakdance. `wpsb-seed source-network` activates it on one subsite only, so its command does not exist on the main site.
 * Version: 0.0.0
 */

if ( defined( 'WP_CLI' ) && WP_CLI ) {
	WP_CLI::add_command(
		'breakdance clear_cache',
		static function () {
			update_option( 'wpsb_e2e_breakdance_cleared', gmdate( 'c' ), false );
			WP_CLI::success( 'Breakdance cache cleared (wp-ssh-bridge E2E stand-in).' );
		}
	);
}
