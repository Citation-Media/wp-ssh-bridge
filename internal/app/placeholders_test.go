package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// placeholderFixture sets up a source with a logo, an empty local site, and a WP-CLI at the
// source that answers the script with report.
func placeholderFixture(t *testing.T, report string) (*App, *bytes.Buffer, string, Config) {
	t.Helper()
	dir := t.TempDir()
	source, local := filepath.Join(dir, "source"), filepath.Join(dir, "local")
	for _, path := range []string{filepath.Join(source, "wp-content/uploads/2026/01"), filepath.Join(local, "wp-content/uploads/2026/01")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	logo := bytes.Buffer{}
	mark := image.NewNRGBA(image.Rect(0, 0, 60, 20))
	for x := 10; x < 50; x++ {
		mark.Set(x, 10, color.NRGBA{200, 0, 0, 255})
	}
	if err := png.Encode(&logo, mark); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "wp-content/uploads/2026/01/it's a logo.png"), logo.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	// Runs the download on this machine; the only other command is the script.
	installFakeSSH(t, dir, `#!/bin/sh
for last; do :; done
case "$last" in
*--skip-plugins*after_wp_config_load*DISABLE_WP_CRON*) printf 'Notice: something\n%s\n' `+shellQuote(report)+` ;;
*tar*) exec sh -c "$last" ;;
esac
`)
	stderr := &bytes.Buffer{}
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, stderr)
	return app, stderr, local, Config{User: "deploy", Host: "example.com", RemotePath: source, LocalWPPath: "."}
}

func TestCreatePlaceholders(t *testing.T) {
	report := `wp-ssh-bridge:{"images":[["2026/01/photo.jpg",1600,900,false],["2026/01/photo-300x169.jpg",300,169,false],["2026/02/cut out.png",400,300,true],["sites/2/2026/01/a.webp",800,600,false],["sites/9/2026/01/a.webp",800,600,false],["2026/01/b.avif",800,600,false],["2026/01/c.gif",300,200,false],["2026/01/large.svg",0,0,false],["2026/01/mine.jpg",10,10,false],["../../wp-config.png",10,10,false],["x.php",10,10,false]],"copies":["2026/01/it's a logo.png","../../wp-config.php"],"sites":[{"directory":"","logos":["2026/01/it's a logo.png"],"colors":["var(--primary)","#0b6e6e"],"title":"Site"},{"directory":"sites/2/","logos":[],"colors":["#c00000"],"title":"I"}]}`
	app, stderr, local, cfg := placeholderFixture(t, report)
	uploads := filepath.Join(local, "wp-content/uploads")
	if err := os.WriteFile(filepath.Join(uploads, "2026/01/mine.jpg"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Twice, as every pull replaces the links of the one before.
	app.createPlaceholders(context.Background(), local, cfg)
	app.createPlaceholders(context.Background(), local, cfg)

	if info, err := os.Lstat(filepath.Join(uploads, "2026/01/it's a logo.png")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("logo not downloaded:\n%s", stderr.String())
	}
	if contents, _ := os.ReadFile(filepath.Join(uploads, "2026/01/mine.jpg")); string(contents) != "mine" {
		t.Error("an existing local file was replaced")
	}
	if entries, err := os.ReadDir(local); err != nil || len(entries) != 1 {
		t.Errorf("files outside the uploads directory: %v, err %v", entries, err)
	}
	for name, want := range map[string]struct {
		format string
		size   image.Point
	}{
		"2026/01/photo.jpg":         {"jpeg", image.Point{1600, 900}},
		"2026/01/photo-300x169.jpg": {"jpeg", image.Point{300, 170}},
		"2026/02/cut out.png":       {"png", image.Point{400, 300}},
		"sites/2/2026/01/a.webp":    {"webp", image.Point{800, 600}},
		"2026/01/b.avif":            {"png", image.Point{800, 600}},
		"2026/01/c.gif":             {"gif", image.Point{300, 200}},
	} {
		target, err := os.Readlink(filepath.Join(uploads, name))
		if err != nil || filepath.IsAbs(target) {
			t.Fatalf("%s should be a relative link, got %q, err %v\n%s", name, target, err, stderr.String())
		}
		contents, err := os.ReadFile(filepath.Join(uploads, name))
		if err != nil {
			t.Fatal(err)
		}
		picture, format, err := image.Decode(bytes.NewReader(contents))
		if err != nil || format != want.format || picture.Bounds().Size() != want.size {
			t.Fatalf("%s: format %s, err %v", name, format, err)
		}
		if picture.At(0, 0) == picture.At(want.size.X/2, want.size.Y/2+1) {
			t.Errorf("%s shows no logo in the middle", name)
		}
		if _, _, _, alpha := picture.At(0, 0).RGBA(); (alpha < 0x8000) != (name == "2026/02/cut out.png") {
			t.Errorf("%s: unexpected opacity %x", name, alpha)
		}
	}
	if contents, err := os.ReadFile(filepath.Join(uploads, "2026/01/large.svg")); err != nil || !strings.Contains(string(contents), "<svg") {
		t.Errorf("unexpected SVG placeholder %q, err %v", contents, err)
	}

	// Each site of a network shows its own color; one that no longer exists the main site's.
	for name, red := range map[string]bool{"sites/2/2026/01/a.webp": true, "sites/9/2026/01/a.webp": false, "2026/01/b.avif": false} {
		contents, err := os.ReadFile(filepath.Join(uploads, name))
		if err != nil {
			t.Fatal(err)
		}
		picture, _, err := image.Decode(bytes.NewReader(contents))
		if err != nil {
			t.Fatal(err)
		}
		if r, g, _, _ := picture.At(0, 0).RGBA(); (r > g) != red {
			t.Errorf("%s has the color of another site", name)
		}
	}

	files, err := realUploads(local)
	if want := []string{"wp-content/uploads/2026/01/it's a logo.png", "wp-content/uploads/2026/01/mine.jpg"}; err != nil || !slices.Equal(files, want) {
		t.Errorf("realUploads = %v, err %v, want %v", files, err, want)
	}

	cfg.CloneImages = true
	if err := prepareFilesPull(local, cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(uploads, "2026/01/photo.jpg")); err == nil || placeholdersExist(local) {
		t.Error("a pull with uploads should remove the placeholders")
	}
	if !fileExists(filepath.Join(uploads, "2026/01/mine.jpg")) {
		t.Error("removing the placeholders deleted a real file")
	}
}

func TestCreatePlaceholdersWarnsWhenTheSourceDoesNotAnswer(t *testing.T) {
	app, stderr, local, cfg := placeholderFixture(t, "nothing")
	app.createPlaceholders(context.Background(), local, cfg)
	if !strings.Contains(stderr.String(), "Could not create placeholder images") {
		t.Errorf("expected a warning, got:\n%s", stderr.String())
	}
}

// A link must neither reach the target nor cost it the image the link stands in for.
func TestPushSendsOnlyRealUploads(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "rsync.args")
	installFakeSSH(t, dir, "#!/bin/sh\nexit 0\n")
	installFakeCommand(t, dir, "rsync", `#!/bin/sh
for arg; do
	echo "$arg"
	case "$arg" in --files-from=*) tr '\000' '\n' < "${arg#--files-from=}" ;; esac
done >> `+shellQuote(log)+`
echo -- >> `+shellQuote(log)+`
`)
	uploads := filepath.Join(dir, "wp-content/uploads")
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "new.jpg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := linkPlaceholders(uploads, sourceImages{Images: []sourceImage{{Path: "photo.jpg", Width: 10, Height: 10}}}); err != nil {
		t.Fatal(err)
	}
	app := newApp(strings.NewReader(""), io.Discard, io.Discard)
	cfg := Config{PushUser: "deploy", PushHost: "example.com", PushRemotePath: "/var/www/html", LocalWPPath: "."}
	if err := app.filesPush(context.Background(), dir, cfg, false); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	runs := strings.Split(strings.TrimSpace(string(contents)), "\n--\n")
	if len(runs) != 2 || !strings.Contains(runs[0], "--delete\n") || !strings.Contains(runs[0], "--exclude=/wp-content/uploads/\n") {
		t.Fatalf("the first run should mirror everything but the uploads:\n%s", contents)
	}
	if strings.Contains(runs[1], "--delete") || !strings.Contains(runs[1], "\nwp-content/uploads/new.jpg\n") || strings.Contains(runs[1], "photo.jpg") {
		t.Errorf("the second run should send only real uploads and delete nothing:\n%s", runs[1])
	}
}

func TestPlaceholderForSharesFilesAndShades(t *testing.T) {
	large := placeholderFor(sourceImage{Path: "2026/01/photo-scaled.jpg", Width: 6000, Height: 4000})
	small := placeholderFor(sourceImage{Path: "2026/01/photo-300x200.jpg", Width: 301, Height: 199})
	if large.width != 2550 || large.height != 1700 || small.name() != fmt.Sprintf("300x200-%d.jpg", large.shade) {
		t.Errorf("unexpected images %+v and %+v", large, small)
	}
	if unknown := placeholderFor(sourceImage{Path: "x.JPEG"}); unknown.width != 1200 || unknown.height != 800 || unknown.extension != ".jpg" {
		t.Errorf("unexpected image without a known size: %+v", unknown)
	}
}

func TestBatchBySize(t *testing.T) {
	if got := batchBySize([]string{"aaaa", "bbbb", "cccc"}, 14); len(got) != 2 || !slices.Equal(got[0], []string{"aaaa", "bbbb"}) || !slices.Equal(got[1], []string{"cccc"}) {
		t.Errorf("unexpected batches %v", got)
	}
}

func TestParseCSSColor(t *testing.T) {
	for value, want := range map[string]color.RGBA{
		"#0b6e6e":                  {11, 110, 110, 255},
		"FFF":                      {255, 255, 255, 255},
		"#0b6e6e80":                {11, 110, 110, 255},
		"rgb(11, 110, 110)":        {11, 110, 110, 255},
		"rgba(11,110,110,0.5)":     {11, 110, 110, 255},
		"hsl(0, 100%, 50%)":        {255, 0, 0, 255},
		"hsl(120deg 100% 25% / 1)": {0, 128, 0, 255},
	} {
		if got, ok := parseCSSColor(value); !ok || got != want {
			t.Errorf("parseCSSColor(%q) = %v, %v, want %v", value, got, ok, want)
		}
	}
	for _, value := range []string{"", "var(--primary)", "oklch(0.5 0.1 200)", "#12345", "red"} {
		if got, ok := parseCSSColor(value); ok {
			t.Errorf("parseCSSColor(%q) = %v, want none", value, got)
		}
	}
}

func TestReadLogoFormats(t *testing.T) {
	dir := t.TempDir()
	vector := filepath.Join(dir, "logo.svg")
	if err := os.WriteFile(vector, []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50"><circle cx="50" cy="25" r="20" fill="#c00"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	logo, err := readLogo(vector)
	if err != nil {
		t.Fatal(err)
	}
	if logo.Bounds().Size() != (image.Point{1000, 500}) || !hasTransparentCorner(logo) {
		t.Errorf("unexpected vector logo: %v", logo.Bounds())
	}
	for name, contents := range map[string]string{"empty.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"/>`, "broken.svg": "no svg", "broken.png": "no png"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readLogo(path); err == nil {
			t.Errorf("readLogo(%s) should fail, so the next logo is used", name)
		}
	}
}

func TestPlaceholderStyleFallsBackToTitle(t *testing.T) {
	style := newPlaceholderStyle(t.TempDir(), sourceSite{Logos: []string{"missing.png"}, Title: "Müller & Söhne"})
	if style.color != placeholderGray || style.mark == nil || !style.silhouette {
		t.Errorf("unexpected style %+v", style)
	}
	if style := newPlaceholderStyle(t.TempDir(), sourceSite{}); style.mark != nil {
		t.Error("a site without logo and title should get plain placeholders")
	}
}

func TestUploadPathAcceptsOnlyImagesInsideUploads(t *testing.T) {
	for image, want := range map[string]string{
		"2026/01/logo.png": "2026/01/logo.png",
		"logo.SVG":         "logo.SVG",
		"../wp-config.png": "",
		"/etc/logo.png":    "",
		"2026/01/logo.php": "",
		"a.png\nb.png":     "",
		"":                 "",
	} {
		if got, _ := uploadPath(image); got != want {
			t.Errorf("uploadPath(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestSkipPlaceholdersConfigEnvAndFlag(t *testing.T) {
	cfg := Config{}
	cfg.applyEnv([]string{"WP_SSH_SKIP_PLACEHOLDERS=true"})
	if !cfg.SkipPlaceholders {
		t.Error("expected WP_SSH_SKIP_PLACEHOLDERS to set SkipPlaceholders")
	}
	opts, err := parseConfigCommand("pull", []string{"--skip-placeholders"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.apply(Config{}).SkipPlaceholders {
		t.Error("expected --skip-placeholders to set SkipPlaceholders")
	}
	path := filepath.Join(t.TempDir(), ".wp-ssh.yaml")
	if err := os.WriteFile(path, []byte("skip_placeholders: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := readConfigFile(path)
	if err != nil || !loaded.SkipPlaceholders {
		t.Errorf("expected skip_placeholders config key to set SkipPlaceholders, err = %v", err)
	}
}
