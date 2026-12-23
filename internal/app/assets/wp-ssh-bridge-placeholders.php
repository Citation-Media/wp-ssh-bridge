<?php
/**
 * Plugin Name: wp-ssh-bridge placeholder images
 * Description: Answers requests for uploads a pull left out with a placeholder in the size the page expects. Written by wp-ssh-bridge for local copies only; a push never sends this file.
 */

if ( ! defined( 'ABSPATH' ) ) {
	exit;
}

/**
 * Serves the request when it asks for an image missing from the uploads directory.
 *
 * Web servers hand requests for files that do not exist to WordPress. This runs before
 * plugins and the theme load, so a page full of missing images stays fast.
 */
function wp_ssh_bridge_serve_placeholder() {
	if ( ( defined( 'WP_CLI' ) && WP_CLI ) || empty( $_SERVER['REQUEST_URI'] ) || empty( $_SERVER['REQUEST_METHOD'] ) || ! in_array( $_SERVER['REQUEST_METHOD'], array( 'GET', 'HEAD' ), true ) ) {
		return;
	}
	$path = rawurldecode( (string) strtok( $_SERVER['REQUEST_URI'], '?' ) );
	if ( ! preg_match( '/\.(?:jpe?g|png|gif|webp|avif|svg|bmp)$/i', $path ) || false !== strpos( $path, '..' ) || false !== strpos( $path, "\0" ) ) {
		return;
	}
	$uploads = wp_get_upload_dir();
	$prefix  = rtrim( (string) parse_url( $uploads['baseurl'], PHP_URL_PATH ), '/' ) . '/';
	if ( '/' === $prefix || 0 !== strpos( $path, $prefix ) ) {
		return;
	}
	$file = substr( $path, strlen( $prefix ) );
	if ( is_file( $uploads['basedir'] . '/' . $file ) ) {
		return;
	}

	$width    = 0;
	$height   = 0;
	$original = $file;
	if ( preg_match( '/^(.+)-(\d{1,5})x(\d{1,5})(?:@2x)?(\.\w+)$/', $file, $match ) ) {
		$original = $match[1] . $match[4];
		$width    = (int) $match[2];
		$height   = (int) $match[3];
	}

	// The pull brings the logo and the site icon, but not their smaller versions. WordPress
	// stores a very large upload as name-scaled.png, while its smaller versions keep the name.
	$type = wp_ssh_bridge_image_type( $original );
	if ( $original !== $file && $type ) {
		foreach ( array( $original, preg_replace( '/(\.\w+)$/', '-scaled$1', $original ) ) as $candidate ) {
			if ( is_file( $uploads['basedir'] . '/' . $candidate ) ) {
				wp_ssh_bridge_send_image( $type, file_get_contents( $uploads['basedir'] . '/' . $candidate ) );
			}
		}
	}

	if ( ! $width || ! $height ) {
		list( $width, $height ) = wp_ssh_bridge_attachment_size( $file );
	}
	wp_ssh_bridge_send_image( 'image/svg+xml', wp_ssh_bridge_placeholder_svg( $width, $height, $file, $uploads['basedir'] ) );
}

function wp_ssh_bridge_send_image( $type, $body ) {
	status_header( 200 );
	header( 'Content-Type: ' . $type );
	header( 'Content-Length: ' . strlen( $body ) );
	// The real image may arrive with a later pull --clone-images.
	header( 'Cache-Control: no-cache' );
	header( 'X-WP-SSH-Bridge: placeholder' );
	if ( 'HEAD' !== $_SERVER['REQUEST_METHOD'] ) {
		echo $body; // phpcs:ignore WordPress.Security.EscapeOutput
	}
	exit;
}

/**
 * Looks up the size of a full-size upload in the media library.
 */
function wp_ssh_bridge_attachment_size( $file ) {
	global $wpdb;
	// Image optimizers append their extension: photo.jpg.webp.
	$file   = preg_replace( '/(\.(?:jpe?g|png|gif))\.(?:webp|avif)$/i', '$1', $file );
	$scaled = preg_replace( '/(\.\w+)$/', '-scaled$1', $file );
	$id     = $wpdb->get_var( $wpdb->prepare( "SELECT post_id FROM $wpdb->postmeta WHERE meta_key = '_wp_attached_file' AND meta_value IN (%s, %s) LIMIT 1", $file, $scaled ) );
	$meta   = $id ? get_post_meta( (int) $id, '_wp_attachment_metadata', true ) : array();
	if ( is_array( $meta ) && ! empty( $meta['width'] ) && ! empty( $meta['height'] ) ) {
		return array( (int) $meta['width'], (int) $meta['height'] );
	}
	return array( 1200, 800 );
}

/**
 * Draws the placeholder: the site's color, shaded per image so neighbours stay
 * distinguishable, with the logo or the site title in the middle.
 */
function wp_ssh_bridge_placeholder_svg( $width, $height, $file, $basedir ) {
	$shades = array( -0.16, -0.08, 0, 0.08, 0.16 );
	$name   = preg_replace( '/-\d+x\d+(?=(?:@2x)?\.\w+$)/', '', $file );
	$rgb    = wp_ssh_bridge_shade( wp_ssh_bridge_site_color(), $shades[ abs( crc32( $name ) ) % count( $shades ) ] );
	$light  = ( 0.299 * $rgb[0] + 0.587 * $rgb[1] + 0.114 * $rgb[2] ) > 160;
	$ink    = $light ? array( 31, 41, 55 ) : array( 255, 255, 255 );

	$svg = sprintf(
		'<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="%1$d" height="%2$d" viewBox="0 0 %1$d %2$d"><rect width="100%%" height="100%%" fill="rgb(%3$s)"/>',
		$width,
		$height,
		implode( ',', $rgb )
	);
	// Too small to recognize anything in it.
	if ( min( $width, $height ) >= 40 ) {
		$logo = wp_ssh_bridge_logo( $basedir );
		$svg .= $logo ? wp_ssh_bridge_logo_svg( $logo, $width, $height, $ink ) : wp_ssh_bridge_title_svg( $width, $height, $ink );
	}
	return $svg . '</svg>';
}

function wp_ssh_bridge_logo_svg( $logo, $width, $height, $ink ) {
	$filter = '';
	$svg    = '';
	if ( $logo['transparent'] ) {
		// Only the logo's shape, in one color, so it stands out on any background.
		$svg    = sprintf(
			'<filter id="ink" color-interpolation-filters="sRGB"><feColorMatrix values="0 0 0 0 %.3F 0 0 0 0 %.3F 0 0 0 0 %.3F 0 0 0 1 0"/></filter>',
			$ink[0] / 255,
			$ink[1] / 255,
			$ink[2] / 255
		);
		$filter = ' filter="url(#ink)"';
	}
	$source = 'data:' . $logo['type'] . ';base64,' . base64_encode( $logo['body'] );
	return $svg . sprintf(
		'<image x="%.1F" y="%.1F" width="%.1F" height="%.1F" opacity="0.8" preserveAspectRatio="xMidYMid meet"%s xlink:href="%s"/>',
		$width * 0.3,
		$height * 0.3,
		$width * 0.4,
		$height * 0.4,
		$filter,
		$source
	);
}

function wp_ssh_bridge_title_svg( $width, $height, $ink ) {
	$title  = trim( wp_specialchars_decode( (string) get_option( 'blogname' ), ENT_QUOTES ) );
	$length = preg_match_all( '/./us', $title );
	if ( ! $length ) {
		return '';
	}
	return sprintf(
		'<text x="50%%" y="50%%" text-anchor="middle" dominant-baseline="central" font-family="system-ui,sans-serif" font-weight="600" font-size="%.1F" fill="rgb(%s)" opacity="0.8">%s</text>',
		min( $height * 0.14, $width * 0.5 / ( $length * 0.62 ) ),
		implode( ',', $ink ),
		htmlspecialchars( $title, ENT_QUOTES | ENT_XML1, 'UTF-8' )
	);
}

/**
 * Finds the logo, or else the site icon, among the files the pull brought.
 */
function wp_ssh_bridge_logo( $basedir ) {
	foreach ( array( get_theme_mod( 'custom_logo' ), get_option( 'site_icon' ) ) as $id ) {
		$file = is_numeric( $id ) && $id ? get_post_meta( (int) $id, '_wp_attached_file', true ) : '';
		$type = $file ? wp_ssh_bridge_image_type( $file ) : '';
		$path = $basedir . '/' . $file;
		// Every placeholder on a page embeds it.
		if ( ! $type || ! is_file( $path ) || filesize( $path ) > 512 * 1024 ) {
			continue;
		}
		$body = (string) file_get_contents( $path );
		return array(
			'type'        => $type,
			'body'        => $body,
			'transparent' => 'image/svg+xml' === $type || wp_ssh_bridge_is_transparent( $type, $body ),
		);
	}
	return null;
}

function wp_ssh_bridge_image_type( $file ) {
	$types = array(
		'jpg'  => 'image/jpeg',
		'jpeg' => 'image/jpeg',
		'png'  => 'image/png',
		'gif'  => 'image/gif',
		'webp' => 'image/webp',
		'avif' => 'image/avif',
		'svg'  => 'image/svg+xml',
	);
	$extension = strtolower( pathinfo( $file, PATHINFO_EXTENSION ) );
	return isset( $types[ $extension ] ) ? $types[ $extension ] : '';
}

/**
 * Tells a cut-out logo from one on a solid background by its corners.
 */
function wp_ssh_bridge_is_transparent( $type, $body ) {
	if ( 'image/jpeg' === $type || ! function_exists( 'imagecreatefromstring' ) ) {
		return false;
	}
	$image = @imagecreatefromstring( $body ); // phpcs:ignore WordPress.PHP.NoSilencedErrors
	if ( ! $image ) {
		return false;
	}
	$right  = imagesx( $image ) - 1;
	$bottom = imagesy( $image ) - 1;
	foreach ( array( array( 0, 0 ), array( $right, 0 ), array( 0, $bottom ), array( $right, $bottom ) ) as $corner ) {
		$color = imagecolorsforindex( $image, imagecolorat( $image, $corner[0], $corner[1] ) );
		if ( $color['alpha'] > 100 ) {
			return true;
		}
	}
	return false;
}

/**
 * Reads the site's main color from Elementor, the theme's settings, or its theme.json.
 */
function wp_ssh_bridge_site_color() {
	$candidates = array();

	$kit = (int) get_option( 'elementor_active_kit' );
	$kit = $kit ? get_post_meta( $kit, '_elementor_page_settings', true ) : array();
	if ( is_array( $kit ) && ! empty( $kit['system_colors'] ) && is_array( $kit['system_colors'] ) ) {
		$colors       = array_column( $kit['system_colors'], 'color', '_id' );
		$candidates[] = isset( $colors['primary'] ) ? $colors['primary'] : '';
	}

	foreach ( array( 'primary_color', 'accent_color', 'link_color' ) as $name ) {
		$candidates[] = get_theme_mod( $name );
	}

	foreach ( array( get_stylesheet_directory(), get_template_directory() ) as $directory ) {
		$theme   = is_readable( $directory . '/theme.json' ) ? json_decode( (string) file_get_contents( $directory . '/theme.json' ), true ) : null;
		$palette = isset( $theme['settings']['color']['palette'] ) && is_array( $theme['settings']['color']['palette'] ) ? array_column( $theme['settings']['color']['palette'], 'color', 'slug' ) : array();
		foreach ( array( 'primary', 'brand', 'accent' ) as $slug ) {
			$candidates[] = isset( $palette[ $slug ] ) ? $palette[ $slug ] : '';
		}
	}

	foreach ( $candidates as $color ) {
		if ( is_string( $color ) && preg_match( '/^#?([0-9a-f]{3}|[0-9a-f]{6})(?:[0-9a-f]{2})?$/i', trim( $color ), $match ) ) {
			$hex = 3 === strlen( $match[1] ) ? preg_replace( '/(.)/', '$1$1', $match[1] ) : $match[1];
			return array_map( 'hexdec', str_split( $hex, 2 ) );
		}
	}
	return array( 148, 158, 172 );
}

function wp_ssh_bridge_shade( $rgb, $amount ) {
	$target = $amount < 0 ? 0 : 255;
	foreach ( $rgb as $index => $channel ) {
		$rgb[ $index ] = (int) round( $channel + ( $target - $channel ) * abs( $amount ) );
	}
	return $rgb;
}

wp_ssh_bridge_serve_placeholder();
