package app

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// dumpURLRewrite replaces site URLs in a database dump before the import. WP-CLI's
// search-replace writes every changed row back on its own, which takes far longer than
// the import itself.
//
// It follows what search-replace does: serialized values stay valid, array keys, guid
// columns, and primary keys stay as they are, and URLs with JSON-escaped slashes change
// too. Unlike a series of search-replace runs it replaces each URL once, so a target such
// as example.com.ddev.site is not rewritten again by the pair for example.com.
type dumpURLRewrite struct {
	// prefix limits the rewrite to the installation's tables, in case the dump holds others.
	prefix   string
	pairs    []replacementPair
	replacer *strings.Replacer
	// needles are the shortest texts a line must contain for any pair to match.
	needles [][]byte
	// leftovers are unique columns holding a URL, by table. Two rows may end up equal, which
	// would fail the whole import, so WP-CLI handles these afterwards, row by row.
	leftovers map[string]map[string]bool

	columns []dumpColumn
	table   string
	cells   []sqlCell
}

// dumpColumn is what the rewrite needs to know about a column.
type dumpColumn struct {
	name      string
	text      bool
	primary   bool
	unique    bool
	maxLength int
	// countsBytes is set for text columns, whose limit is in bytes instead of characters.
	countsBytes bool
}

func newDumpURLRewrite(prefix string, pairs []replacementPair) *dumpURLRewrite {
	rewrite := &dumpURLRewrite{prefix: prefix, pairs: pairs, leftovers: map[string]map[string]bool{}}
	arguments := []string{}
	searched := []string{}
	for _, pair := range pairs {
		arguments = append(arguments, pair.old, pair.new)
		searched = append(searched, pair.old)
		if escaped := strings.ReplaceAll(pair.old, "/", `\/`); escaped != pair.old {
			arguments = append(arguments, escaped, strings.ReplaceAll(pair.new, "/", `\/`))
			searched = append(searched, escaped)
		}
	}
	rewrite.replacer = strings.NewReplacer(arguments...)
	sort.SliceStable(searched, func(i, j int) bool { return len(searched[i]) < len(searched[j]) })
	kept := []string{}
	for _, text := range searched {
		covered := false
		for _, shorter := range kept {
			covered = covered || strings.Contains(text, shorter)
		}
		if !covered {
			kept = append(kept, text)
			rewrite.needles = append(rewrite.needles, appendSQLEscaped(nil, []byte(text)))
		}
	}
	return rewrite
}

func (r *dumpURLRewrite) mayMatch(text []byte) bool {
	for _, needle := range r.needles {
		if bytes.Contains(text, needle) {
			return true
		}
	}
	return false
}

// replaceValue replaces the URLs in one stored value. A string inside serialized data may
// hold serialized data itself.
func (r *dumpURLRewrite) replaceValue(value []byte) []byte {
	if looksSerialized(value) {
		walker := serializedWalker{data: value, rewrite: r.replaceValue}
		if rewritten, err := walker.run(); err == nil {
			return rewritten
		}
	}
	return []byte(r.replacer.Replace(string(value)))
}

// run copies a dump from input to output with the URLs replaced. After an error the output
// is incomplete and must be thrown away.
func (r *dumpURLRewrite) run(input io.Reader, output io.Writer) error {
	writer := bufio.NewWriterSize(output, 1<<20)
	err := walkDump(input, func(line []byte, rowsAt int, columns []dumpColumn, table string) error {
		if rowsAt < 0 || !strings.HasPrefix(table, r.prefix) || !r.mayMatch(line) {
			_, err := writer.Write(line)
			return err
		}
		r.columns, r.table = columns, table
		return r.rewriteRows(writer, line, rowsAt)
	})
	if err != nil {
		return err
	}
	return writer.Flush()
}

func (r *dumpURLRewrite) rewriteRows(writer *bufio.Writer, line []byte, position int) error {
	copied := 0
	err := eachDumpRow(line, position, &r.cells, func(cells []sqlCell) error {
		if len(cells) != len(r.columns) {
			return errors.New("a row does not match the columns of its table")
		}
		for i := range cells {
			cell, column := &cells[i], &r.columns[i]
			if !cell.quoted || !column.text || column.primary || strings.EqualFold(column.name, "guid") || !r.mayMatch(line[cell.content:cell.end]) {
				continue
			}
			value := line[cell.content : cell.end-1]
			if cell.escaped {
				value = unescapeSQL(value)
			}
			replaced := r.replaceValue(value)
			if bytes.Equal(replaced, value) {
				continue
			}
			if column.unique {
				if r.leftovers[r.table] == nil {
					r.leftovers[r.table] = map[string]bool{}
				}
				r.leftovers[r.table][column.name] = true
				continue
			}
			// WordPress refuses an update that does not fit, and a cut URL helps nobody.
			if !column.fits(replaced) {
				continue
			}
			literal := appendSQLEscaped(make([]byte, 0, len(replaced)+16), replaced)
			_, _ = writer.Write(line[copied:cell.content])
			_, _ = writer.Write(literal)
			copied = cell.end - 1
		}
		return nil
	})
	if err != nil {
		return err
	}
	_, err = writer.Write(line[copied:])
	return err
}

func (c *dumpColumn) fits(value []byte) bool {
	if c.maxLength == 0 || len(value) <= c.maxLength {
		return true
	}
	return !c.countsBytes && utf8.RuneCount(value) <= c.maxLength
}

// eachDumpRow calls visit for every row on a line, starting at position.
func eachDumpRow(line []byte, position int, cells *[]sqlCell, visit func([]sqlCell) error) error {
	for {
		for position < len(line) && line[position] == ' ' {
			position++
		}
		if position >= len(line) || line[position] != '(' {
			return errors.New("an INSERT statement has a malformed row")
		}
		var err error
		*cells, position, err = parseInsertRow(line, position+1, (*cells)[:0])
		if err != nil {
			return err
		}
		if err := visit(*cells); err != nil {
			return err
		}
		if position >= len(line) || line[position] != ',' {
			return nil
		}
		position++
		if len(bytes.TrimSpace(line[position:])) == 0 {
			return nil
		}
	}
}

// walkDump reads a mysqldump line by line. rowsAt is where a line's rows start, or -1 for
// a line without any. MariaDB's client puts each row on its own line and MySQL's keeps a
// statement on one; strings escape their line breaks, so a row never spans two lines.
func walkDump(input io.Reader, visit func(line []byte, rowsAt int, columns []dumpColumn, table string) error) error {
	reader := bufio.NewReaderSize(input, 1<<20)
	var long []byte
	var definition, columns []dumpColumn
	table := ""
	inCreate, inInsert, inRoutine := false, false, false
	for {
		line, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long[:0], line...)
			for errors.Is(err, bufio.ErrBufferFull) {
				line, err = reader.ReadSlice('\n')
				long = append(long, line...)
			}
			line = long
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(line) == 0 {
			break
		}
		rowsAt := -1
		content := bytes.TrimRight(line, "\r\n")
		switch {
		case inInsert:
			if len(content) > 0 {
				rowsAt = 0
			}
		case bytes.HasPrefix(line, []byte("DELIMITER ")):
			inRoutine = string(bytes.TrimSpace(content[len("DELIMITER "):])) != ";"
		case inRoutine:
			// The body of a trigger is code, even where it reads like an INSERT.
		case createTableStatement.Match(content):
			table = createTableName(content)
			definition, inCreate = nil, true
		case inCreate && line[0] == ')':
			inCreate = false
		case inCreate:
			definition = appendDumpColumn(definition, content)
		case bytes.Contains(content, []byte("`"+pseudonymizedMarkerRow)):
			// The pseudonymization closes the dump with its own marker, which holds no URL.
		case insertOrReplace.Match(content):
			prefix := "INSERT INTO `" + table + "`"
			valuesAt := bytes.Index(content, []byte(" VALUES"))
			if table == "" || !bytes.HasPrefix(content, []byte(prefix)) || valuesAt < 0 {
				return errors.New("the dump holds an INSERT statement in an unknown form")
			}
			columns = namedDumpColumns(definition, content[len(prefix):valuesAt])
			inInsert = true
			if start := valuesAt + len(" VALUES"); len(bytes.TrimSpace(content[start:])) > 0 {
				rowsAt = start
			}
		}
		if visitErr := visit(line, rowsAt, columns, table); visitErr != nil {
			return visitErr
		}
		if inInsert && bytes.HasSuffix(content, []byte(";")) {
			inInsert = false
		}
		if err != nil {
			break
		}
	}
	if inInsert {
		return errors.New("the dump ends inside an INSERT statement")
	}
	return nil
}

// appendDumpColumn reads one line of a CREATE TABLE body.
func appendDumpColumn(columns []dumpColumn, line []byte) []dumpColumn {
	if parsed, ok := parseColumnDefinition(line); ok {
		trimmed := bytes.TrimLeft(line, " \t")
		kind := strings.ToLower(string(bytes.TrimLeft(trimmed[len(parsed.name)+2:], " ")))
		column := dumpColumn{name: parsed.name, maxLength: parsed.maxLength}
		column.countsBytes = strings.HasPrefix(kind, "text") || strings.HasPrefix(kind, "tinytext") || strings.HasPrefix(kind, "mediumtext") || strings.HasPrefix(kind, "longtext")
		column.text = column.countsBytes || strings.HasPrefix(kind, "varchar") || strings.HasPrefix(kind, "char") || strings.HasPrefix(kind, "json")
		return append(columns, column)
	}
	primary := bytes.HasPrefix(bytes.TrimLeft(line, " \t"), []byte("PRIMARY KEY "))
	names := parseUniqueKeyColumns(line)
	if primary {
		names = parseUniqueKeyColumns(bytes.Replace(line, []byte("PRIMARY KEY "), []byte("UNIQUE KEY "), 1))
	}
	for _, name := range names {
		for i := range columns {
			if columns[i].name == name {
				columns[i].primary = columns[i].primary || primary
				columns[i].unique = columns[i].unique || !primary
			}
		}
	}
	return columns
}

// namedDumpColumns applies the column list of an INSERT, which mysqldump writes for tables
// with generated columns.
func namedDumpColumns(definition []dumpColumn, list []byte) []dumpColumn {
	if bytes.IndexByte(list, '(') < 0 {
		return definition
	}
	columns := []dumpColumn{}
	for i, name := range strings.Split(string(list), "`") {
		if i%2 == 0 {
			continue
		}
		column := dumpColumn{name: name}
		for _, known := range definition {
			if known.name == name {
				column = known
			}
		}
		columns = append(columns, column)
	}
	return columns
}

// errDumpURLFound ends the search for the site URL early.
var errDumpURLFound = errors.New("site URL found")

// dumpSiteURL returns the home URL the dump stores, falling back to siteurl, as
// storedSiteURL does for an imported database.
func dumpSiteURL(input io.Reader, prefix string) (string, error) {
	home, siteURL := "", ""
	cells := []sqlCell{}
	err := walkDump(input, func(line []byte, rowsAt int, columns []dumpColumn, table string) error {
		if rowsAt < 0 || table != prefix+"options" {
			if home != "" || siteURL != "" {
				if rowsAt >= 0 {
					return errDumpURLFound
				}
			}
			return nil
		}
		if !bytes.Contains(line, []byte("'home'")) && !bytes.Contains(line, []byte("'siteurl'")) {
			return nil
		}
		nameAt, valueAt := -1, -1
		for i, column := range columns {
			switch column.name {
			case "option_name":
				nameAt = i
			case "option_value":
				valueAt = i
			}
		}
		if nameAt < 0 || valueAt < 0 {
			return errors.New("the options table has unknown columns")
		}
		return eachDumpRow(line, rowsAt, &cells, func(cells []sqlCell) error {
			if len(cells) != len(columns) || !cells[nameAt].quoted || !cells[valueAt].quoted {
				return nil
			}
			value := string(unescapeSQL(line[cells[valueAt].content : cells[valueAt].end-1]))
			if urlBase(value) == "" {
				return nil
			}
			switch string(line[cells[nameAt].content : cells[nameAt].end-1]) {
			case "home":
				home = value
				return errDumpURLFound
			case "siteurl":
				siteURL = value
			}
			return nil
		})
	})
	if err != nil && !errors.Is(err, errDumpURLFound) {
		return "", err
	}
	return firstNonEmpty(home, siteURL), nil
}

// planDumpURLRewrite prepares the replacement for the downloaded dump. It returns nil when
// nothing is to be replaced or the dump does not tell enough, and the step after the
// import then decides and reports as it does without a rewrite.
func (a *App) planDumpURLRewrite(projectRoot string, cfg Config, dumpPath string) *dumpURLRewrite {
	if cfg.SkipSearchReplace || !fileExists(filepath.Join(localWPRoot(projectRoot, cfg), "wp-config.php")) {
		return nil
	}
	prefix, err := readPullSourceTablePrefix(projectRoot)
	if err != nil || prefix == "" {
		return nil
	}
	file, err := os.Open(dumpPath)
	if err != nil {
		return nil
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return nil
	}
	defer reader.Close()
	oldURL, err := dumpSiteURL(reader, prefix)
	if err != nil || oldURL == "" {
		return nil
	}
	pairs := a.replacementPairsFrom(projectRoot, cfg, oldURL)
	if len(pairs) == 0 {
		return nil
	}
	return newDumpURLRewrite(prefix, pairs)
}

// renameLeftovers follows a clone's --db-prefix, which renames the imported tables.
func (r *dumpURLRewrite) renameLeftovers(renames []tableRename) {
	renamed := map[string]map[string]bool{}
	for table, columns := range r.leftovers {
		for _, rename := range renames {
			if rename.from == table {
				table = rename.to
				break
			}
		}
		renamed[table] = columns
	}
	r.leftovers = renamed
}

// replaceLeftoverURLs lets WP-CLI replace the URLs in unique columns, one row at a time.
func (a *App) replaceLeftoverURLs(ctx context.Context, projectRoot string, cfg Config, rewrite *dumpURLRewrite) error {
	if len(rewrite.leftovers) == 0 {
		return nil
	}
	tables := make([]string, 0, len(rewrite.leftovers))
	for table := range rewrite.leftovers {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	return a.runStep("Replacing WordPress URLs in unique columns", "WordPress URLs in unique columns replaced", func() error {
		for _, table := range tables {
			columns := make([]string, 0, len(rewrite.leftovers[table]))
			for column := range rewrite.leftovers[table] {
				columns = append(columns, column)
			}
			sort.Strings(columns)
			for _, pair := range rewrite.pairs {
				if err := a.runWPWithFilteredWarnings(ctx, projectRoot, cfg, "search-replace", pair.old, pair.new, table, "--all-tables-with-prefix", "--include-columns="+strings.Join(columns, ","), "--precise", "--no-report"); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
