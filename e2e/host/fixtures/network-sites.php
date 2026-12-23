<?php
/**
 * Moves two subsites to hosts of their own and gives every site of the network data that
 * names its URL. Runs through `wp eval-file` from `wpsb-seed source-network`.
 */

global $wpdb;

$hosts = array(
	3 => 'third.wpsb.test',
	4 => 'shop.source.wpsb.test',
);
foreach ( $hosts as $site_id => $host ) {
	wp_update_site(
		$site_id,
		array(
			'domain' => $host,
			'path'   => '/',
		)
	);
	update_blog_option( $site_id, 'home', "https://$host" );
	update_blog_option( $site_id, 'siteurl', "https://$host" );
}

foreach ( get_sites( array( 'fields' => 'ids' ) ) as $site_id ) {
	switch_to_blog( $site_id );
	$home = get_option( 'home' );
	wp_insert_post(
		array(
			'post_title'   => 'Network links',
			'post_status'  => 'publish',
			'post_content' => "$home/about/",
		)
	);
	update_option(
		'wpsb_e2e_network',
		array(
			'url'    => "$home/ü",
			'json'   => wp_json_encode( array( 'url' => "$home/json/" ) ),
			'nested' => serialize( array( 'url' => "$home/nested/" ) ),
		)
	);
	// A unique column, which the CLI leaves to WP-CLI after the import.
	$table = $wpdb->prefix . 'wpsb_links';
	$wpdb->query( "CREATE TABLE $table (id INT PRIMARY KEY, url VARCHAR(190), UNIQUE KEY url (url))" );
	$wpdb->insert(
		$table,
		array(
			'id'  => 1,
			'url' => "$home/unique/",
		)
	);
	$directory = wp_upload_dir()['basedir'] . '/2026/09';
	wp_mkdir_p( $directory );
	file_put_contents( "$directory/source-$site_id.jpg", "uploaded on site $site_id" );
	restore_current_blog();
}
