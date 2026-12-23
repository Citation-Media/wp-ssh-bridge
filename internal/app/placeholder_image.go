package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/HugoSmits86/nativewebp"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp" // logo formats
)

var (
	// placeholderGray fills placeholders of a site whose main color is unknown.
	placeholderGray = color.RGBA{148, 158, 172, 255}
	// placeholderShades lighten or darken the main color, so neighbours stay apart.
	placeholderShades = [3]float64{-0.12, 0, 0.12}
)

// placeholderStyle is what all placeholders of a site share.
type placeholderStyle struct {
	color color.RGBA
	// mark is the logo, or the site title drawn as one; nil leaves the area plain.
	mark image.Image
	// silhouette draws only the shape of the mark, in one color that stands out.
	silhouette bool
	// scale is the share of the width and height the mark may take.
	scale float64
}

func newPlaceholderStyle(uploads string, site sourceSite) placeholderStyle {
	style := placeholderStyle{color: placeholderGray, scale: 0.4}
	for _, candidate := range site.Colors {
		if parsed, ok := parseCSSColor(candidate); ok {
			style.color = parsed
			break
		}
	}
	for _, logo := range site.Logos {
		file, ok := uploadPath(logo)
		if !ok {
			continue
		}
		mark, err := readLogo(filepath.Join(uploads, file))
		if err == nil {
			style.mark, style.silhouette = mark, hasTransparentCorner(mark)
			return style
		}
	}
	if title := drawTitle(site.Title); title != nil {
		style.mark, style.silhouette, style.scale = title, true, 0.5
	}
	return style
}

// placeholderImage is one generated file, which many images of about the same size share.
type placeholderImage struct {
	// site is the directory of the site whose logo and color it shows.
	site   string
	width  int
	height int
	shade  int
	// clear keeps the area translucent, for images with transparency.
	clear     bool
	extension string
}

func (picture placeholderImage) name() string {
	kind := strconv.Itoa(picture.shade)
	if picture.clear {
		kind = "clear"
	}
	site := ""
	if id := strings.Trim(strings.TrimPrefix(picture.site, "sites/"), "/"); id != "" {
		site = "site-" + id + "-"
	}
	return fmt.Sprintf("%s%dx%d-%s%s", site, picture.width, picture.height, kind, picture.extension)
}

// createAll writes the images into directory.
func (style placeholderStyle) createAll(directory string, images []placeholderImage) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	jobs := make(chan placeholderImage)
	var wait sync.WaitGroup
	var mutex sync.Mutex
	var failure error
	for range runtime.NumCPU() {
		wait.Go(func() {
			for picture := range jobs {
				if err := style.create(directory, picture); err != nil {
					mutex.Lock()
					failure = err
					mutex.Unlock()
				}
			}
		})
	}
	for _, picture := range images {
		jobs <- picture
	}
	close(jobs)
	wait.Wait()
	return failure
}

func (style placeholderStyle) create(directory string, picture placeholderImage) error {
	contents := bytes.Buffer{}
	if err := style.encode(&contents, picture); err != nil {
		return err
	}
	// Many images share the file, so software that writes to one of them must not get
	// through to it.
	path := filepath.Join(directory, picture.name())
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, contents.Bytes(), 0o444)
}

func (style placeholderStyle) encode(contents *bytes.Buffer, picture placeholderImage) error {
	background := shadeColor(style.color, placeholderShades[picture.shade-1])
	if picture.extension == ".svg" {
		// Too large for a copy, so an illustration.
		_, err := fmt.Fprintf(contents, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect width="100%%" height="100%%" fill="#%02x%02x%02x" fill-opacity="%.2f"/></svg>`,
			picture.width, picture.height, picture.width, picture.height, style.color.R, style.color.G, style.color.B, clearOpacity)
		return err
	}
	var drawn image.Image
	if picture.clear {
		drawn = style.drawClear(picture.width, picture.height)
	} else {
		drawn = style.draw(picture.width, picture.height, background)
	}
	switch picture.extension {
	case ".jpg":
		return jpeg.Encode(contents, drawn, &jpeg.Options{Quality: 80})
	case ".gif":
		return gif.Encode(contents, drawn, &gif.Options{NumColors: 256})
	case ".webp":
		return nativewebp.Encode(contents, drawn, nil)
	}
	return png.Encode(contents, drawn)
}

// clearOpacity marks the area of a transparent image without covering what is behind it.
const clearOpacity = 0.14

// drawClear shows the mark in the main color on a hint of it.
func (style placeholderStyle) drawClear(width int, height int) image.Image {
	palette := make(color.Palette, inkLevels)
	for level := range palette {
		opacity := clearOpacity + (0.7-clearOpacity)*float64(level)/(inkLevels-1)
		palette[level] = color.NRGBA{style.color.R, style.color.G, style.color.B, channelValue(255 * opacity)}
	}
	canvas := image.NewPaletted(image.Rect(0, 0, width, height), palette)
	if style.silhouette {
		style.drawSilhouette(canvas)
	}
	return canvas
}

// inkLevels is the number of steps between the background and the ink of a silhouette.
const inkLevels = 32

func (style placeholderStyle) draw(width int, height int, background color.RGBA) image.Image {
	bounds := image.Rect(0, 0, width, height)
	box := style.markBox(bounds)
	if !box.Empty() && !style.silhouette {
		canvas := image.NewRGBA(bounds)
		draw.Draw(canvas, bounds, image.NewUniform(background), image.Point{}, draw.Src)
		xdraw.CatmullRom.Scale(canvas, box, style.mark, style.mark.Bounds(), draw.Over, nil)
		return canvas
	}

	ink := color.RGBA{255, 255, 255, 255}
	if luminance(background) > 160 {
		ink = color.RGBA{31, 41, 55, 255}
	}
	// A palette from the background to the ink keeps the files at a few kilobytes.
	palette := make(color.Palette, inkLevels)
	for level := range palette {
		palette[level] = mixColors(background, ink, 0.85*float64(level)/(inkLevels-1))
	}
	canvas := image.NewPaletted(bounds, palette)
	style.drawSilhouette(canvas)
	return canvas
}

// markBox is where the mark goes, or empty in an image too small to recognize it.
func (style placeholderStyle) markBox(bounds image.Rectangle) image.Rectangle {
	if style.mark == nil || min(bounds.Dx(), bounds.Dy()) < 40 {
		return image.Rectangle{}
	}
	return fitInside(style.mark.Bounds(), bounds, style.scale)
}

// drawSilhouette picks a step of the canvas palette by the opacity of the mark.
func (style placeholderStyle) drawSilhouette(canvas *image.Paletted) {
	box := style.markBox(canvas.Bounds())
	if box.Empty() {
		return
	}
	scaled := image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), style.mark, style.mark.Bounds(), draw.Src, nil)
	for y := range box.Dy() {
		for x := range box.Dx() {
			alpha := int(scaled.RGBAAt(x, y).A)
			canvas.SetColorIndex(box.Min.X+x, box.Min.Y+y, uint8((alpha*(inkLevels-1)+127)/255))
		}
	}
}

// fitInside centers a box with the mark's proportions, at most scale of either side.
func fitInside(mark image.Rectangle, canvas image.Rectangle, scale float64) image.Rectangle {
	if mark.Empty() {
		return image.Rectangle{}
	}
	factor := min(scale*float64(canvas.Dx())/float64(mark.Dx()), scale*float64(canvas.Dy())/float64(mark.Dy()))
	width, height := int(factor*float64(mark.Dx())), int(factor*float64(mark.Dy()))
	x, y := (canvas.Dx()-width)/2, (canvas.Dy()-height)/2
	return image.Rect(x, y, x+width, y+height)
}

// maxLogoPixels keeps a huge logo from exhausting memory.
const maxLogoPixels = 40_000_000

func readLogo(path string) (image.Image, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		return readSVGLogo(contents)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(contents))
	if err != nil {
		return nil, err
	}
	if config.Width*config.Height > maxLogoPixels {
		return nil, errors.New("the logo is too large")
	}
	logo, _, err := image.Decode(bytes.NewReader(contents))
	return logo, err
}

// readSVGLogo rasterizes a vector logo. The renderer covers a part of SVG only, so a logo
// it cannot draw is an error, and the caller falls back to the next one.
func readSVGLogo(contents []byte) (logo image.Image, err error) {
	defer func() {
		if recover() != nil {
			logo, err = nil, errors.New("the SVG logo could not be drawn")
		}
	}()
	icon, err := oksvg.ReadIconStream(bytes.NewReader(contents), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}
	if icon.ViewBox.W <= 0 || icon.ViewBox.H <= 0 {
		return nil, errors.New("the SVG logo has no size")
	}
	factor := 1000 / math.Max(icon.ViewBox.W, icon.ViewBox.H)
	width, height := max(1, int(icon.ViewBox.W*factor)), max(1, int(icon.ViewBox.H*factor))
	icon.SetTarget(0, 0, float64(width), float64(height))
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	icon.Draw(rasterx.NewDasher(width, height, rasterx.NewScannerGV(width, height, canvas, canvas.Bounds())), 1)
	for index := 3; index < len(canvas.Pix); index += 4 {
		if canvas.Pix[index] > 0 {
			return canvas, nil
		}
	}
	return nil, errors.New("the SVG logo is empty")
}

// hasTransparentCorner tells a cut-out logo from one on a solid background.
func hasTransparentCorner(logo image.Image) bool {
	bounds := logo.Bounds()
	for _, corner := range []image.Point{bounds.Min, {bounds.Max.X - 1, bounds.Min.Y}, {bounds.Min.X, bounds.Max.Y - 1}, {bounds.Max.X - 1, bounds.Max.Y - 1}} {
		if _, _, _, alpha := logo.At(corner.X, corner.Y).RGBA(); alpha < 0x4000 {
			return true
		}
	}
	return false
}

// drawTitle draws the site title on a transparent background, or returns nil for an empty
// one.
func drawTitle(title string) image.Image {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return nil
	}
	if runes := []rune(title); len(runes) > 40 {
		title = strings.TrimSpace(string(runes[:39])) + "…"
	}
	parsed, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 96, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil
	}
	defer face.Close()
	metrics := face.Metrics()
	width := font.MeasureString(face, title).Ceil()
	canvas := image.NewRGBA(image.Rect(0, 0, max(width, 1), (metrics.Ascent + metrics.Descent).Ceil()))
	drawer := font.Drawer{Dst: canvas, Src: image.White, Face: face, Dot: fixed.Point26_6{Y: metrics.Ascent}}
	drawer.DrawString(title)
	return canvas
}

var (
	hexColor        = regexp.MustCompile(`^#?(?:([0-9a-fA-F]{6})(?:[0-9a-fA-F]{2})?|([0-9a-fA-F]{3})[0-9a-fA-F]?)$`)
	functionalColor = regexp.MustCompile(`^(rgb|hsl)a?\(\s*([0-9.]+)(?:deg)?[\s,]+([0-9.]+)%?[\s,]+([0-9.]+)%?\s*(?:[,/].*)?\)$`)
)

// parseCSSColor reads the notations color settings use. Others, such as a reference to a
// CSS variable, are not a color it can resolve.
func parseCSSColor(value string) (color.RGBA, bool) {
	value = strings.TrimSpace(value)
	if match := hexColor.FindStringSubmatch(value); match != nil {
		digits := match[1]
		if short := match[2]; short != "" {
			digits = string([]byte{short[0], short[0], short[1], short[1], short[2], short[2]})
		}
		number, err := strconv.ParseUint(digits, 16, 32)
		return color.RGBA{uint8(number >> 16), uint8(number >> 8), uint8(number), 255}, err == nil
	}
	match := functionalColor.FindStringSubmatch(strings.ToLower(value))
	if match == nil {
		return color.RGBA{}, false
	}
	channels := [3]float64{}
	for index := range channels {
		number, err := strconv.ParseFloat(match[index+2], 64)
		if err != nil {
			return color.RGBA{}, false
		}
		channels[index] = number
	}
	if match[1] == "hsl" {
		return hslColor(channels[0], min(channels[1], 100)/100, min(channels[2], 100)/100), true
	}
	return color.RGBA{channelValue(channels[0]), channelValue(channels[1]), channelValue(channels[2]), 255}, true
}

func hslColor(hue float64, saturation float64, lightness float64) color.RGBA {
	channel := func(offset float64) uint8 {
		position := math.Mod(offset+hue/30, 12)
		amplitude := saturation * min(lightness, 1-lightness)
		return channelValue(255 * (lightness - amplitude*max(-1, min(position-3, 9-position, 1))))
	}
	return color.RGBA{channel(0), channel(8), channel(4), 255}
}

func channelValue(value float64) uint8 {
	return uint8(math.Round(max(0, min(255, value))))
}

func luminance(c color.RGBA) float64 {
	return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
}

func mixColors(from color.RGBA, to color.RGBA, amount float64) color.RGBA {
	mix := func(a uint8, b uint8) uint8 {
		return channelValue(float64(a) + (float64(b)-float64(a))*amount)
	}
	return color.RGBA{mix(from.R, to.R), mix(from.G, to.G), mix(from.B, to.B), 255}
}

func shadeColor(c color.RGBA, amount float64) color.RGBA {
	if amount < 0 {
		return mixColors(c, color.RGBA{0, 0, 0, 255}, -amount)
	}
	return mixColors(c, color.RGBA{255, 255, 255, 255}, amount)
}
