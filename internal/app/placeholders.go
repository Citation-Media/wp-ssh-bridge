package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	uploadsDirectory = "wp-content/uploads"
	// placeholderDirectory holds the generated images. The images a pull leaves out are
	// links to them, which is also how a push tells them from real ones.
	placeholderDirectory = uploadsDirectory + "/wp-ssh-bridge"
	// sourceImagesPrefix starts the line in which the script reports its result.
	sourceImagesPrefix = "wp-ssh-bridge:"
)

//go:embed assets/source-images.php
var sourceImagesScript string

// sourceImages is what the script found at the source. Paths are relative to the uploads
// directory.
type sourceImages struct {
	Images []sourceImage `json:"images"`
	Copies []string      `json:"copies"`
	Sites  []sourceSite  `json:"sites"`
}

// sourceSite is what the stand-ins of one site show. Directory is its place below the
// uploads directory, such as sites/2/, and empty for the main site or a single one.
type sourceSite struct {
	Directory string   `json:"directory"`
	Logos     []string `json:"logos"`
	Colors    []string `json:"colors"`
	Title     string   `json:"title"`
}

type sourceImage struct {
	Path   string
	Width  int
	Height int
	Clear  bool
}

// UnmarshalJSON reads the list form, which keeps a large library's report small.
func (picture *sourceImage) UnmarshalJSON(data []byte) error {
	fields := []any{&picture.Path, &picture.Width, &picture.Height, &picture.Clear}
	return json.Unmarshal(data, &fields)
}

// createPlaceholders puts a stand-in in the place of every image a pull left out, so the
// database needs no change. Logos, icons, and very small images are downloaded instead. The
// site works without them, so problems are warnings.
func (a *App) createPlaceholders(ctx context.Context, root string, cfg Config) {
	wpRoot := localWPRoot(root, cfg)
	if cfg.CloneImages || cfg.SkipPlaceholders {
		return
	}
	var found sourceImages
	if err := a.runStep("Reading image sizes at the pull source", "Image sizes read", func() (err error) {
		found, err = a.readSourceImages(ctx, root, cfg.pullTarget())
		return err
	}); err != nil {
		a.UI.Warning("Could not create placeholder images, so images the pull left out are missing: %s", err)
		return
	}
	uploads := filepath.Join(wpRoot, filepath.FromSlash(uploadsDirectory))
	// The images may have changed at the source, and a download must not run into a link.
	if err := removePlaceholders(uploads); err != nil {
		a.UI.Warning("Could not replace the placeholder images of an earlier pull: %s", err)
		return
	}
	// Before the drawing, which needs the logo.
	if err := a.pullSmallImages(ctx, root, cfg.pullTarget(), uploads, found.Copies); err != nil {
		a.UI.Warning("Could not download the site logo and icons: %s", err)
	}
	if len(found.Images) == 0 {
		return
	}
	if err := a.runStepResult("Creating placeholder images", func() (string, error) {
		count, err := linkPlaceholders(uploads, found)
		return fmt.Sprintf("%d missing %s replaced by placeholders", count, pluralNoun(count, "image")), err
	}); err != nil {
		a.UI.Warning("Could not create all placeholder images: %s", err)
	}
}

// readSourceImages runs the embedded script at the source, without its plugins and themes.
func (a *App) readSourceImages(ctx context.Context, root string, target RemoteTarget) (sourceImages, error) {
	code := "$private = array(" + phpStringList(privateUploadDirectories) + ");\n" + strings.TrimPrefix(sourceImagesScript, "<?php\n")
	// Booting WordPress to inspect the media library can start due cron jobs
	// and write the doing_cron lock to the source. Suppress the scheduler for
	// this invocation only, after the site's own wp-config.php has run.
	const noCron = `--exec=WP_CLI::add_hook("after_wp_config_load", static function () { if (!defined("DISABLE_WP_CRON")) define("DISABLE_WP_CRON", true); });`
	output, err := a.outputSSH(ctx, root, target, a.remoteWPCommand(target, noCron, "eval", code))
	if err != nil {
		return sourceImages{}, err
	}
	return parseSourceImages(output)
}

// parseSourceImages finds the report below whatever the site printed before it.
func parseSourceImages(output string) (sourceImages, error) {
	found := sourceImages{}
	lines := nonEmptyLines(output)
	for index := len(lines) - 1; index >= 0; index-- {
		if payload, ok := strings.CutPrefix(lines[index], sourceImagesPrefix); ok {
			return found, json.Unmarshal([]byte(payload), &found)
		}
	}
	return found, errors.New("WP-CLI returned no result")
}

// linkPlaceholders draws the images and links every missing one to its stand-in. It returns
// the number of links.
func linkPlaceholders(uploads string, found sourceImages) (int, error) {
	sites := map[string]sourceSite{}
	for _, site := range found.Sites {
		sites[site.Directory] = site
	}
	links := map[string]placeholderImage{}
	needed := map[placeholderImage]bool{}
	images := map[string][]placeholderImage{}
	for _, missing := range found.Images {
		file, ok := uploadPath(missing.Path)
		if !ok {
			continue
		}
		// A real local file stays.
		if _, err := os.Lstat(filepath.Join(uploads, file)); err == nil {
			continue
		}
		picture := placeholderFor(missing)
		if _, ok := sites[picture.site]; !ok {
			// A directory a deleted site left behind.
			picture.site = ""
		}
		links[file] = picture
		if !needed[picture] {
			needed[picture] = true
			images[picture.site] = append(images[picture.site], picture)
		}
	}
	if len(links) == 0 {
		return 0, nil
	}
	directory := filepath.Join(uploads, path.Base(placeholderDirectory))
	for site, pictures := range images {
		if err := newPlaceholderStyle(uploads, sites[site]).createAll(directory, pictures); err != nil {
			return 0, err
		}
	}
	count := 0
	for file, picture := range links {
		link := filepath.Join(uploads, file)
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return count, err
		}
		// Relative, so the link also holds inside a container that mounts the project
		// somewhere else.
		target, err := filepath.Rel(filepath.Dir(link), filepath.Join(directory, picture.name()))
		if err != nil {
			return count, err
		}
		if err := os.Symlink(target, link); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// maxPlaceholderLength is WordPress' own limit for the longer side of an image.
const maxPlaceholderLength = 2560

// placeholderFor picks the stand-in for an image. Sizes are rounded by up to 2.5 percent, so
// a large media library shares a limited number of files, and three shades keep neighbours
// apart. All sizes of one image have the same shade.
func placeholderFor(missing sourceImage) placeholderImage {
	extension := strings.ToLower(path.Ext(missing.Path))
	switch extension {
	case ".jpeg":
		extension = ".jpg"
	case ".jpg", ".png", ".webp", ".svg":
	case ".gif":
		// A GIF has no translucent colors.
		if missing.Clear {
			extension = ".png"
		}
	default:
		// Browsers and PHP go by the contents of an image, not by its name.
		extension = ".png"
	}
	width, height := missing.Width, missing.Height
	if width <= 0 || height <= 0 {
		width, height = 1200, 800
	}
	shrink := min(1, maxPlaceholderLength/float64(max(width, height)))
	picture := placeholderImage{
		site:      siteUploads.FindString(missing.Path),
		width:     roundPlaceholderLength(float64(width) * shrink),
		height:    roundPlaceholderLength(float64(height) * shrink),
		shade:     1,
		clear:     missing.Clear && extension != ".jpg",
		extension: extension,
	}
	if !picture.clear && extension != ".svg" {
		name := resizedImageSuffix.ReplaceAllString(path.Base(missing.Path), "")
		picture.shade += int(crc32.ChecksumIEEE([]byte(name)) % uint32(len(placeholderShades)))
	}
	return picture
}

// siteUploads is the directory of one site of a network.
var siteUploads = regexp.MustCompile(`^sites/[0-9]+/`)

// resizedImageSuffix is what WordPress appends to the name of an image, up to its end.
var resizedImageSuffix = regexp.MustCompile(`(?:-[0-9]+x[0-9]+(?:@2x)?|-scaled)?(?:\.[A-Za-z0-9]+){1,2}$`)

func roundPlaceholderLength(length float64) int {
	step := 50.0
	switch {
	case length < 100:
		step = 1
	case length < 400:
		step = 5
	case length < 1000:
		step = 10
	}
	return max(1, int(math.Round(length/step)*step))
}

// placeholdersExist reports whether links stand in for images of this copy.
func placeholdersExist(wpRoot string) bool {
	return fileExists(filepath.Join(wpRoot, filepath.FromSlash(placeholderDirectory)))
}

// removePlaceholders deletes the links and images of an earlier pull.
func removePlaceholders(uploads string) error {
	directory := filepath.Join(uploads, path.Base(placeholderDirectory))
	if !fileExists(directory) {
		return nil
	}
	if err := walkUploads(uploads, func(file string, placeholder bool) error {
		if placeholder {
			return os.Remove(filepath.Join(uploads, file))
		}
		return nil
	}); err != nil {
		return err
	}
	// Last, so an interrupted run is finished by the next one.
	return os.RemoveAll(directory)
}

// realUploads lists the files in the uploads directory that are not placeholders, relative
// to the WordPress root.
func realUploads(wpRoot string) ([]string, error) {
	files := []string{}
	err := walkUploads(filepath.Join(wpRoot, filepath.FromSlash(uploadsDirectory)), func(file string, placeholder bool) error {
		if !placeholder {
			files = append(files, path.Join(uploadsDirectory, filepath.ToSlash(file)))
		}
		return nil
	})
	return files, err
}

// walkUploads visits every file and link outside the placeholder directory.
func walkUploads(uploads string, visit func(file string, placeholder bool) error) error {
	directory := filepath.Join(uploads, path.Base(placeholderDirectory))
	// The directory itself may be a link to another disk.
	return filepath.WalkDir(uploads+string(filepath.Separator), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if filepath.Clean(name) == directory {
				return filepath.SkipDir
			}
			return nil
		}
		placeholder := false
		if entry.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(name)
			if err != nil {
				return err
			}
			placeholder = !filepath.IsAbs(target) && filepath.Dir(filepath.Join(filepath.Dir(name), target)) == directory
		}
		file, err := filepath.Rel(uploads, name)
		if err != nil {
			return err
		}
		return visit(file, placeholder)
	})
}

// pullSmallImages downloads the files the script picked. Files that exist locally are left
// alone.
func (a *App) pullSmallImages(ctx context.Context, root string, target RemoteTarget, uploads string, files []string) error {
	missing := []string{}
	for _, name := range files {
		file, ok := uploadPath(name)
		if ok && !fileExists(filepath.Join(uploads, file)) {
			missing = append(missing, filepath.ToSlash(file))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		return err
	}
	return a.runStep("Downloading the site logo and icons", "Site logo and icons downloaded", func() error {
		for _, batch := range batchBySize(missing, maxFileListBytes) {
			if err := a.tarPipeFromRemote(ctx, root, target, packUploadsCommand(target, batch), uploads); err != nil {
				return err
			}
		}
		return nil
	})
}

// maxFileListBytes stays well below the 128 KB Linux allows for one argument, and the
// command goes to the remote shell as one.
const maxFileListBytes = 60_000

func batchBySize(files []string, limit int) [][]string {
	batches := [][]string{}
	size := limit + 1
	for _, file := range files {
		length := len(shellQuote(file)) + 1
		if size+length > limit {
			batches = append(batches, nil)
			size = 0
		}
		batches[len(batches)-1] = append(batches[len(batches)-1], file)
		size += length
	}
	return batches
}

// packUploadsCommand packs the files that still exist at the source.
func packUploadsCommand(target RemoteTarget, files []string) string {
	quoted := make([]string, 0, len(files))
	for _, file := range files {
		// The prefix keeps tar from reading a name as an option.
		quoted = append(quoted, shellQuote("./"+file))
	}
	return strings.Join([]string{
		"set -eu;",
		"cd " + shellQuote(trimTrailingSlash(target.RemotePath)+"/"+uploadsDirectory) + ";",
		"set --;",
		"for file in " + strings.Join(quoted, " ") + "; do",
		`if [ -f "$file" ]; then set -- "$@" "$file"; fi;`,
		"done;",
		`[ $# -gt 0 ] || { echo 'the files do not exist at the source' >&2; exit 2; };`,
		`tar -czhf - "$@"`,
	}, " ")
}

// uploadPath checks a path the source reported and returns it in local form. Anything but an
// image or icon file inside the uploads directory is refused.
func uploadPath(name string) (string, bool) {
	if name == "" || strings.ContainsAny(name, "\\\r\n\x00") || !filepath.IsLocal(name) {
		return "", false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg", ".bmp",
		".ico", ".woff", ".woff2", ".ttf", ".otf", ".eot", ".css", ".json":
		return filepath.Clean(filepath.FromSlash(name)), true
	}
	return "", false
}
