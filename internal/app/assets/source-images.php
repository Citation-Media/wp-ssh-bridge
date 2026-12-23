<?php
/**
 * Run by `wp eval` on the source of a pull that leaves the uploads out. Only reads: prints
 * which images exist there, in which size, and what the CLI needs to draw stand-ins for
 * them.
 *
 * The CLI sets $private, the names of upload directories with visitors' files.
 */

final class WP_SSH_Bridge_Images {
	const IMAGES = '/\.(?:jpe?g|png|gif|webp|avif|bmp|svg)$/i';
	// Without these files an icon font shows empty boxes. A set of Elementor's custom icons
	// comes with its own stylesheet.
	const ICONS = '~\.(?:ico|woff2?|ttf|otf|eot)$|(?:^|/)elementor/custom-icons/.+\.(?:css|json|svg)$~i';
	// A copy of an image instead of a stand-in: small enough to hardly matter, such as an
	// icon, and inside the media library's own directories.
	const LIBRARY    = '~^(?:sites/\d+/)?(?:\d{4}/\d{2}/)?[^/]+$~';
	const SMALL      = 20480;
	const VECTOR     = 1048576;
	const ALL_COPIES = 52428800;

	private $basedir;
	private $private;
	/** Path below uploads => size in bytes. */
	private $found = array();
	/** Path => array( width, height, transparent ) of the images opened so far. */
	private $opened = array();
	/** Paths of the files to copy. */
	private $copies = array();
	private $copied = 0;

	public function __construct( array $private ) {
		$this->basedir = WP_CONTENT_DIR . '/uploads/';
		$this->private = $private;
	}

	public function run() {
		if ( is_dir( $this->basedir ) ) {
			$this->read_directory();
		}
		$sites = $this->read_sites();
		foreach ( $this->found as $path => $bytes ) {
			if ( ! isset( $this->copies[ $path ] ) && $this->is_worth_a_copy( $path, $bytes ) && $this->copied + $bytes <= self::ALL_COPIES ) {
				$this->copies[ $path ] = true;
				$this->copied         += $bytes;
			}
		}

		$images = array();
		foreach ( array_keys( $this->found ) as $path ) {
			if ( ! isset( $this->copies[ $path ] ) && preg_match( self::IMAGES, $path ) ) {
				$images[] = array_merge( array( (string) $path ), $this->describe( $path ) );
			}
		}
		return array(
			'images' => $images,
			'copies' => array_map( 'strval', array_keys( $this->copies ) ),
			'sites'  => $sites,
		);
	}

	private function read_directory() {
		$private = $this->private;
		$tree    = new RecursiveCallbackFilterIterator(
			new RecursiveDirectoryIterator( $this->basedir, FilesystemIterator::SKIP_DOTS ),
			function ( $file ) use ( $private ) {
				return ! $file->isDir() || ( ! $file->isLink() && ! in_array( $file->getFilename(), $private, true ) );
			}
		);
		foreach ( new RecursiveIteratorIterator( $tree, RecursiveIteratorIterator::LEAVES_ONLY, RecursiveIteratorIterator::CATCH_GET_CHILD ) as $file ) {
			$path = str_replace( '\\', '/', substr( $file->getPathname(), strlen( $this->basedir ) ) );
			// JSON cannot carry a name in another encoding.
			if ( $file->isFile() && ( preg_match( self::IMAGES, $path ) || preg_match( self::ICONS, $path ) ) && preg_match( '//u', $path ) ) {
				$this->found[ $path ] = $file->getSize();
			}
		}
	}

	private function is_worth_a_copy( $path, $bytes ) {
		if ( preg_match( self::ICONS, $path ) ) {
			return $bytes <= self::VECTOR;
		}
		if ( ! preg_match( self::LIBRARY, $path ) ) {
			return false;
		}
		if ( preg_match( '/\.svg$/i', $path ) ) {
			return $bytes <= self::VECTOR;
		}
		// The sizes of a photo are small as well, so its original decides.
		$original = $this->original( $path );
		return $bytes <= self::SMALL && ( null === $original || $this->found[ $original ] <= self::SMALL );
	}

	/** The image a resized one, such as photo-300x200.jpg, was made from. */
	private function original( $path ) {
		if ( preg_match( '/^(.+)-\d{1,5}x\d{1,5}(?:@2x)?((?:\.\w+)?\.\w+)$/', $path, $match ) ) {
			foreach ( array( $match[1] . '-scaled' . $match[2], $match[1] . $match[2] ) as $candidate ) {
				if ( isset( $this->found[ $candidate ] ) ) {
					return $candidate;
				}
			}
		}
		return null;
	}

	/** Width, height, and whether the image has transparent areas; opens originals only. */
	private function describe( $path ) {
		$original = $this->original( $path );
		$source   = null === $original ? $path : $original;
		if ( ! isset( $this->opened[ $source ] ) ) {
			$this->opened[ $source ] = $this->open( $this->basedir . $source );
		}
		$description = $this->opened[ $source ];
		if ( null !== $original && preg_match( '/-(\d{1,5})x(\d{1,5})(@2x)?(?:\.\w+)?\.\w+$/', $path, $match ) ) {
			$factor         = empty( $match[3] ) ? 1 : 2;
			$description[0] = $factor * (int) $match[1];
			$description[1] = $factor * (int) $match[2];
		}
		return $description;
	}

	private function open( $file ) {
		$start = (string) @file_get_contents( $file, false, null, 0, 4096 );
		$size  = @getimagesize( $file );
		$clear = false;
		if ( "\x89PNG" === substr( $start, 0, 4 ) && strlen( $start ) > 25 ) {
			$clear = in_array( ord( $start[25] ), array( 4, 6 ), true ) || false !== strpos( $start, 'tRNS' );
		} elseif ( 'WEBPVP8X' === substr( $start, 8, 8 ) || 'WEBPVP8L' === substr( $start, 8, 8 ) ) {
			// The flags of the extended format, or the alpha bit behind the lossless size.
			$clear = strlen( $start ) > 24 && 0 !== ( ord( $start[ 'X' === $start[15] ? 20 : 24 ] ) & 0x10 );
		} elseif ( 'GIF' === substr( $start, 0, 3 ) && preg_match( '/\x21\xF9\x04(.)/s', $start, $match ) ) {
			$clear = 1 === ( ord( $match[1] ) & 1 );
		}
		return array( $size ? (int) $size[0] : 0, $size ? (int) $size[1] : 0, $clear );
	}

	/**
	 * Marks the logo and icon of every site for copying. Returns what each site's stand-ins
	 * show: its directory below uploads, its logos and colors, best first, and its title.
	 */
	private function read_sites() {
		$result = array();
		$sites  = is_multisite() ? get_sites( array( 'number' => 0, 'fields' => 'ids' ) ) : array( 0 );
		foreach ( $sites as $site ) {
			if ( $site ) {
				switch_to_blog( $site );
			}
			$logos  = array();
			$prefix = $site && ! is_main_site() ? "sites/$site/" : '';
			$mods   = get_option( 'theme_mods_' . get_option( 'stylesheet' ) );
			foreach ( array( is_array( $mods ) && isset( $mods['custom_logo'] ) ? $mods['custom_logo'] : 0, get_option( 'site_logo' ), get_option( 'site_icon' ) ) as $id ) {
				$file = is_scalar( $id ) && (int) $id > 0 ? get_post_meta( (int) $id, '_wp_attached_file', true ) : '';
				if ( ! is_string( $file ) || ! isset( $this->found[ $prefix . $file ] ) ) {
					continue;
				}
				$this->copies[ $prefix . $file ] = true;
				if ( ! in_array( $prefix . $file, $logos, true ) ) {
					$logos[] = $prefix . $file;
				}
				$meta      = get_post_meta( (int) $id, '_wp_attachment_metadata', true );
				$directory = false === strpos( $file, '/' ) ? '' : dirname( $file ) . '/';
				$names     = array_column( $this->items( $meta, 'sizes' ), 'file' );
				if ( is_array( $meta ) && ! empty( $meta['original_image'] ) ) {
					$names[] = $meta['original_image'];
				}
				foreach ( array_filter( $names, 'is_string' ) as $name ) {
					if ( isset( $this->found[ $prefix . $directory . $name ] ) ) {
						$this->copies[ $prefix . $directory . $name ] = true;
					}
				}
			}
			$result[] = array(
				'directory' => $prefix,
				'logos'     => $logos,
				'colors'    => $this->colors(),
				'title'     => wp_specialchars_decode( (string) get_option( 'blogname' ), ENT_QUOTES ),
			);
			if ( $site ) {
				restore_current_blog();
			}
		}
		return $result;
	}

	/** Collects candidates for the site's main color, best first; the CLI takes the first it can read. */
	private function colors() {
		$colors = array();

		$kit = get_post_meta( (int) get_option( 'elementor_active_kit' ), '_elementor_page_settings', true );
		foreach ( $this->items( $kit, 'system_colors' ) as $color ) {
			if ( isset( $color['_id'], $color['color'] ) && 'primary' === $color['_id'] ) {
				$colors[] = $color['color'];
			}
		}

		$acss = get_option( 'automatic_css_settings' );
		if ( is_array( $acss ) && isset( $acss['color-primary'] ) ) {
			$colors[] = $acss['color-primary'];
		}

		// A Bricks color carries its value, or only the id of an entry in the color palette.
		$palette = array();
		foreach ( (array) get_option( 'bricks_color_palette' ) as $group ) {
			foreach ( $this->items( $group, 'colors' ) as $color ) {
				$palette[] = $color;
			}
		}
		foreach ( (array) get_option( 'bricks_theme_styles' ) as $style ) {
			if ( ! is_array( $style ) || ! isset( $style['settings']['colors']['colorPrimary'] ) || ! is_array( $style['settings']['colors']['colorPrimary'] ) ) {
				continue;
			}
			$primary = $style['settings']['colors']['colorPrimary'];
			foreach ( $palette as $color ) {
				if ( isset( $primary['id'], $color['id'] ) && $primary['id'] === $color['id'] ) {
					$colors = array_merge( $colors, $this->bricks_color( $color ) );
				}
			}
			$colors = array_merge( $colors, $this->bricks_color( $primary ) );
		}
		foreach ( $palette as $color ) {
			$label = ( isset( $color['name'] ) && is_string( $color['name'] ) ? $color['name'] : '' ) . ' ' . ( isset( $color['raw'] ) && is_string( $color['raw'] ) ? $color['raw'] : '' );
			if ( preg_match( '/^primary\b|--(?:\w+-)?primary\)/i', trim( $label ) ) ) {
				$colors = array_merge( $colors, $this->bricks_color( $color ) );
			}
		}

		$mods = get_option( 'theme_mods_' . get_option( 'stylesheet' ) );
		foreach ( array( 'primary_color', 'accent_color', 'link_color' ) as $name ) {
			$colors[] = is_array( $mods ) && isset( $mods[ $name ] ) ? $mods[ $name ] : '';
		}

		foreach ( array_unique( array( get_option( 'stylesheet' ), get_option( 'template' ) ) ) as $theme ) {
			$file     = WP_CONTENT_DIR . '/themes/' . $theme . '/theme.json';
			$settings = is_readable( $file ) ? json_decode( (string) file_get_contents( $file ), true ) : null;
			$entries  = isset( $settings['settings']['color'] ) ? array_column( $this->items( $settings['settings']['color'], 'palette' ), 'color', 'slug' ) : array();
			foreach ( array( 'primary', 'brand', 'accent' ) as $slug ) {
				$colors[] = isset( $entries[ $slug ] ) ? $entries[ $slug ] : '';
			}
		}
		return array_values( array_filter( $colors, 'is_string' ) );
	}

	private function bricks_color( array $color ) {
		return array_values( array_intersect_key( $color, array_flip( array( 'light', 'hex', 'rgb', 'hsl', 'raw' ) ) ) );
	}

	private function items( $data, $key ) {
		return is_array( $data ) && isset( $data[ $key ] ) && is_array( $data[ $key ] ) ? array_filter( $data[ $key ], 'is_array' ) : array();
	}
}

if ( ! defined( 'WP_SSH_BRIDGE_TEST' ) ) {
	wp_raise_memory_limit( 'admin' );
	$wp_ssh_bridge_images = new WP_SSH_Bridge_Images( $private );
	echo "\nwp-ssh-bridge:" . wp_json_encode( $wp_ssh_bridge_images->run(), JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE ) . "\n";
}
