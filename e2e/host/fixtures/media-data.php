<?php
/**
 * Fills the media library: a logo, a site icon, a photo, a small icon, and an icon font. The
 * host has neither GD nor Imagick, so an image is a PNG header with the right size and
 * padding, which is all the pull reads.
 *
 * `wp eval-file media-data.php [subsite id]`
 */

if ( ! empty( $args[0] ) ) {
	switch_to_blog( (int) $args[0] );
}
$directory = wp_get_upload_dir()['basedir'] . '/2026/09';
wp_mkdir_p( $directory );

$chunk = function ( $type, $data ) {
	return pack( 'N', strlen( $data ) ) . $type . $data . pack( 'N', crc32( $type . $data ) );
};
$image = function ( $width, $height, $bytes ) use ( $chunk ) {
	return "\x89PNG\r\n\x1a\n" . $chunk( 'IHDR', pack( 'NNCCCCC', $width, $height, 8, 2, 0, 0, 0 ) ) . $chunk( 'tEXt', "Comment\0" . str_repeat( 'x', $bytes ) ) . $chunk( 'IEND', '' );
};

$ids = array();
foreach ( array( 'logo' => array( 400, 200 ), 'icon' => array( 512, 512 ), 'photo' => array( 1600, 900 ) ) as $name => $size ) {
	$file = "2026/09/wpsb-$name.png";
	file_put_contents( "$directory/wpsb-$name.png", $image( $size[0], $size[1], 30000 ) );
	file_put_contents( "$directory/wpsb-$name-300x169.png", $image( 300, 169, 100 ) );
	$ids[ $name ] = wp_insert_attachment( array( 'post_title' => $name, 'post_mime_type' => 'image/png', 'post_status' => 'inherit' ), $file );
	update_post_meta(
		$ids[ $name ],
		'_wp_attachment_metadata',
		array(
			'width'  => $size[0],
			'height' => $size[1],
			'file'   => $file,
			'sizes'  => array(
				'medium' => array( 'file' => "wpsb-$name-300x169.png", 'width' => 300, 'height' => 169, 'mime-type' => 'image/png' ),
			),
		)
	);
}
set_theme_mod( 'custom_logo', $ids['logo'] );
// Red on a subsite, blue on the main site.
set_theme_mod( 'primary_color', empty( $args[0] ) ? '#1040c0' : '#c02010' );
update_option( 'site_icon', $ids['icon'] );

file_put_contents( "$directory/wpsb-small.png", $image( 24, 24, 100 ) );
file_put_contents( "$directory/wpsb-font.woff2", 'x' );
