package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rewriteOptionsTable = "CREATE TABLE `wp_options` (\n  `option_id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,\n  `option_name` varchar(191) NOT NULL DEFAULT '',\n  `option_value` longtext NOT NULL,\n  PRIMARY KEY (`option_id`),\n  UNIQUE KEY `option_name` (`option_name`)\n) ENGINE=InnoDB;\n"

func rewriteDump(t *testing.T, pairs []replacementPair, dump string) (string, *dumpURLRewrite) {
	t.Helper()
	rewrite := newDumpURLRewrite("wp_", uniqueReplacementPairs(pairs))
	output := bytes.Buffer{}
	if err := rewrite.run(strings.NewReader(dump), &output); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	return output.String(), rewrite
}

func TestDumpURLRewriteValues(t *testing.T) {
	t.Parallel()
	pairs := replacementPairsForURLs("https://example.com", "https://site.example.test")
	for name, test := range map[string]struct{ stored, want string }{
		"plain":               {`see https://example.com/a and example.com`, `see https://site.example.test/a and site.example.test`},
		"http becomes https":  {`http://example.com`, `https://site.example.test`},
		"JSON slashes":        {`{\"u\":\"http:\\/\\/example.com\\/a\"}`, `{\"u\":\"https:\\/\\/site.example.test\\/a\"}`},
		"serialized":          {`a:1:{s:1:\"u\";s:19:\"https://example.com\";}`, `a:1:{s:1:\"u\";s:25:\"https://site.example.test\";}`},
		"serialized twice":    {`a:1:{i:0;s:27:\"s:19:\"https://example.com\";\";}`, `a:1:{i:0;s:33:\"s:25:\"https://site.example.test\";\";}`},
		"object and key":      {`O:8:\"stdClass\":1:{s:11:\"example.com\";s:11:\"example.com\";}`, `O:8:\"stdClass\":1:{s:11:\"example.com\";s:17:\"site.example.test\";}`},
		"length in bytes":     {`a:1:{i:0;s:14:\"ü example.com\";}`, `a:1:{i:0;s:20:\"ü site.example.test\";}`},
		"broken serialized":   {`a:9:{s:1:\"u\";s:19:\"https://example.com\";}`, `a:9:{s:1:\"u\";s:19:\"https://site.example.test\";}`},
		"escapes and (),;":    {`it\'s (\"x\"),\n(1,\'example.com\');`, `it\'s (\"x\"),\n(1,\'site.example.test\');`},
		"unrelated untouched": {`\Z\0 other.com`, `\Z\0 other.com`},
	} {
		row := func(value string) string { return "(7,'x','" + value + "')" }
		for layout, statement := range map[string]func(string) string{
			"MySQL":   func(row string) string { return "INSERT INTO `wp_options` VALUES (1,'a','b')," + row + ";\n" },
			"MariaDB": func(row string) string { return "INSERT INTO `wp_options` VALUES\n(1,'a','b'),\n" + row + ";\n" },
		} {
			got, _ := rewriteDump(t, pairs, rewriteOptionsTable+statement(row(test.stored)))
			if want := rewriteOptionsTable + statement(row(test.want)); got != want {
				t.Errorf("%s, %s:\ngot  %s\nwant %s", name, layout, strings.TrimPrefix(got, rewriteOptionsTable), strings.TrimPrefix(want, rewriteOptionsTable))
			}
		}
	}
}

// A chain of search-replace runs would turn this target into example.com.ddev.site.ddev.site.
func TestDumpURLRewriteReplacesOnce(t *testing.T) {
	t.Parallel()
	got, _ := rewriteDump(t, replacementPairsForURLs("https://example.com", "https://example.com.ddev.site"),
		rewriteOptionsTable+"INSERT INTO `wp_options` VALUES (1,'home','https://example.com');\n")
	if !strings.Contains(got, "'https://example.com.ddev.site')") {
		t.Fatalf("the target was rewritten again:\n%s", got)
	}
}

func TestDumpURLRewriteLeavesColumnsAlone(t *testing.T) {
	t.Parallel()
	table := "CREATE TABLE `wp_x` (\n  `slug` varchar(50) NOT NULL,\n  `guid` varchar(255) NOT NULL,\n  `url` varchar(100) NOT NULL,\n  `short` varchar(12) NOT NULL,\n  `raw` longblob NOT NULL,\n  `made` varchar(50) GENERATED ALWAYS AS (`url`) VIRTUAL,\n  PRIMARY KEY (`slug`),\n  UNIQUE KEY `url` (`url`)\n) ENGINE=InnoDB;\n"
	row := "('example.com','example.com','example.com','example.com',_binary 'example.com')"
	dump := table + "INSERT INTO `wp_x` (`slug`, `guid`, `url`, `short`, `raw`) VALUES " + row + ";\n" +
		strings.ReplaceAll(rewriteOptionsTable, "wp_options", "other_options") + "INSERT INTO `other_options` VALUES (1,'a','example.com');\n" +
		"DELIMITER ;;\nINSERT INTO log VALUES ('example.com');\nDELIMITER ;\n"
	got, rewrite := rewriteDump(t, replacementPairsForURLs("https://example.com", "https://site.example.test"), dump)
	if got != dump {
		t.Fatalf("nothing here may change:\n%s", got)
	}
	if len(rewrite.leftovers) != 1 || !rewrite.leftovers["wp_x"]["url"] || len(rewrite.leftovers["wp_x"]) != 1 {
		t.Fatalf("only the unique column is left to WP-CLI, got %v", rewrite.leftovers)
	}
}

func TestDumpURLRewriteRefusesUnknownDumps(t *testing.T) {
	t.Parallel()
	for name, dump := range map[string]string{
		"insert ignore": rewriteOptionsTable + "INSERT IGNORE INTO `wp_options` VALUES (1,'a','example.com');\n",
		"short row":     rewriteOptionsTable + "INSERT INTO `wp_options` VALUES (1,'example.com');\n",
		"cut off":       rewriteOptionsTable + "INSERT INTO `wp_options` VALUES\n(1,'a','example.com'),\n",
	} {
		rewrite := newDumpURLRewrite("wp_", replacementPairsForURLs("https://example.com", "https://site.example.test"))
		if err := rewrite.run(strings.NewReader(dump), &bytes.Buffer{}); err == nil {
			t.Errorf("%s: want an error, so WP-CLI does the replacement", name)
		}
	}
}

func TestDumpSiteURL(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ rows, want string }{
		"home wins":           {"(1,'siteurl','https://example.com/wp'),(2,'home','https://example.com')", "https://example.com"},
		"siteurl as fallback": {"(1,'siteurl','https://example.com/wp'),(2,'home','')", "https://example.com/wp"},
		"neither":             {"(1,'blogname','home')", ""},
	} {
		dump := strings.ReplaceAll(rewriteOptionsTable, "wp_", "wp_2_") + "INSERT INTO `wp_2_options` VALUES (1,'home','https://two.example.com');\n" +
			rewriteOptionsTable + "INSERT INTO `wp_options` VALUES " + test.rows + ";\n"
		if got, err := dumpSiteURL(strings.NewReader(dump), "wp_"); err != nil || got != test.want {
			t.Errorf("%s: dumpSiteURL() = %q, %v, want %q", name, got, err, test.want)
		}
	}
}

// importAndPostPull imports a dump the way a direct pull does and returns the file the fake
// wp imported and the WP-CLI log.
func importAndPostPull(t *testing.T, dump string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	writeTestWPConfig(t, dir, "wp_", "")
	writeFile(t, pullSourcePrefixPath(dir), "wp_\n")
	file := bytes.Buffer{}
	writer := gzip.NewWriter(&file)
	_, _ = writer.Write([]byte(dump))
	_ = writer.Close()
	writeFile(t, filepath.Join(downloadsDir(dir), "db.sql.gz"), file.String())
	logPath, imported := filepath.Join(dir, "wp.log"), filepath.Join(dir, "imported.sql")
	installFakeCommand(t, dir, "wp", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+shellQuote(logPath)+"\nfor last; do :; done\ncase \"$*\" in\n*'db import'*) cp \"$last\" "+shellQuote(imported)+" ;;\n*'config get table_prefix'*) echo wp_ ;;\n*'SELECT option_value'*) echo https://example.com ;;\n*'plugin list'*) echo '[]' ;;\n*is-installed*|*MULTISITE*) exit 1 ;;\nesac\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	app := newApp(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	cfg := Config{LocalWPPath: ".", LocalURL: "https://site.example.test"}
	if err := app.importLocalDB(context.Background(), dir, cfg, nil); err != nil {
		t.Fatal(err)
	}
	if err := app.postPull(context.Background(), standaloneAdapter{runtime: runtimeContext{Mode: modeStandalone, Root: dir}}, cfg, false); err != nil {
		t.Fatal(err)
	}
	return readTestLog(t, imported), readTestLog(t, logPath)
}

func TestImportReplacesURLsWithoutSearchReplace(t *testing.T) {
	imported, log := importAndPostPull(t, rewriteOptionsTable+"INSERT INTO `wp_options` VALUES (1,'home','https://example.com');\n")
	if !strings.Contains(imported, "'https://site.example.test'") || strings.Contains(log, "search-replace") {
		t.Fatalf("the dump should arrive rewritten and need no search-replace:\n%s\n%s", imported, log)
	}
}

// Every pull that pseudonymizes ends its dump with the marker, in a table other than the last.
func TestImportReplacesURLsInPseudonymizedDump(t *testing.T) {
	marker := string((&pseudonymizeFilter{prefix: "wp_"}).marker())
	dump := rewriteOptionsTable + "INSERT INTO `wp_options` VALUES (1,'home','https://example.com');\nCREATE TABLE `wp_posts` (\n  `ID` bigint(20) NOT NULL\n);\n" + marker
	imported, log := importAndPostPull(t, dump)
	if !strings.Contains(imported, "'https://site.example.test'") || !strings.HasSuffix(imported, marker) || strings.Contains(log, "search-replace") {
		t.Fatalf("the dump should arrive rewritten with its marker and need no search-replace:\n%s\n%s", imported, log)
	}
}

func TestImportLeavesUniqueColumnsToWPCLI(t *testing.T) {
	_, log := importAndPostPull(t, rewriteOptionsTable+"INSERT INTO `wp_options` VALUES (1,'home','https://example.com'),(2,'cache_example.com','x');\n")
	if !strings.Contains(log, "search-replace example.com site.example.test wp_options --all-tables-with-prefix --include-columns=option_name") {
		t.Fatalf("WP-CLI should replace URLs in the unique column:\n%s", log)
	}
}

func TestImportFallsBackToWPCLI(t *testing.T) {
	dump := rewriteOptionsTable + "INSERT INTO `wp_options` VALUES (1,'home','https://example.com');\nINSERT IGNORE INTO `wp_options` VALUES (2,'a','b');\n"
	imported, log := importAndPostPull(t, dump)
	if imported != dump {
		t.Fatalf("the original dump should be imported:\n%s", imported)
	}
	if !strings.Contains(log, "search-replace https://example.com https://site.example.test --all-tables-with-prefix") {
		t.Fatalf("WP-CLI should replace the URLs after the import:\n%s", log)
	}
}
