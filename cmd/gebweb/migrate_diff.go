package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/stdlib"
)

type sqlDialect string

const (
	dialectSQLite   sqlDialect = "sqlite"
	dialectPostgres sqlDialect = "postgres"
	dialectMySQL    sqlDialect = "mysql"
)

type entityColumn struct {
	Field     string  `json:"field"`
	Column    string  `json:"column"`
	Type      string  `json:"type"`
	Nullable  bool    `json:"nullable"`
	Kind      string  `json:"kind"`
	ID        bool    `json:"id"`
	Enum      string  `json:"enum"`
	SQLType   *string `json:"sqlType"`
	Length    *int    `json:"length"`
	Precision *int    `json:"precision"`
	Scale     *int    `json:"scale"`
}

type entityTable struct {
	Class   string         `json:"class"`
	Table   string         `json:"table"`
	Columns []entityColumn `json:"columns"`
	Search  *entitySearch  `json:"search"`
}

type liveColumn struct {
	Name     string
	Type     string
	Nullable bool
}

type liveTable struct {
	Name    string
	Columns []liveColumn
	Search  *liveSearch
}

// introspectRow is one column as a dialect's catalog query reports it.
type introspectRow struct {
	Table    string
	Column   string
	Type     string
	Nullable bool
}

type diffChange struct {
	summary string
	up      []string
	down    []string
	review  string
}

type schemaDiff struct {
	dialect sqlDialect
	changes []diffChange
}

func (d schemaDiff) empty() bool { return len(d.changes) == 0 }

func runMigrateDiff(args []string) int {
	name := "schema_diff"
	entry := "src/main.gb"
	var ignore []string
	connection := ""
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			fmt.Fprintf(os.Stderr, "gebweb migrate diff: %s needs a value\n", args[i])
			return 2
		}
		switch args[i] {
		case "--name":
			name = sanitiseMigrationName(args[i+1])
		case "--entry":
			entry = args[i+1]
		case "--ignore-table":
			ignore = append(ignore, args[i+1])
		case "--connection":
			connection = args[i+1]
		default:
			fmt.Fprintf(os.Stderr, "gebweb migrate diff: unknown flag %q\n", args[i])
			return 2
		}
		i++
	}
	if name == "" {
		fmt.Fprintln(os.Stderr, "gebweb migrate diff: --name must be non-empty after sanitisation")
		return 2
	}
	entities, err := loadEntitySchema(entry)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb migrate diff: %v\n", err)
		return 1
	}
	db, _, err := openMigrationDB(connection)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb migrate diff: %v\n", err)
		return 1
	}
	defer db.Close()
	dialect := dialectOf(db)
	live, err := readLive(db, dialect)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb migrate diff: reading the schema: %v\n", err)
		return 1
	}
	for _, w := range searchWarnings(dialect, entities) {
		fmt.Fprintf(os.Stderr, "gebweb migrate diff: warning: %s\n", w)
	}
	diff := diffSchema(dialect, entities, live, ignore)
	if diff.empty() {
		fmt.Println("no changes")
		return 0
	}
	if err := os.MkdirAll(migrationsDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb migrate diff: %v\n", err)
		return 1
	}
	now := time.Now().UTC()
	for versionTaken(now.Format("20060102150405")) {
		now = now.Add(time.Second)
	}
	file := filepath.Join(migrationsDir, now.Format("20060102150405")+"_"+name+".sql")
	if err := os.WriteFile(file, []byte(diff.render(now)), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb migrate diff: %v\n", err)
		return 1
	}
	fmt.Printf("wrote %s\n", file)
	for _, c := range diff.changes {
		if c.review != "" {
			fmt.Printf("  review: %s\n", c.summary)
		} else {
			fmt.Printf("  %s\n", c.summary)
		}
	}
	return 0
}

func versionTaken(version string) bool {
	matches, _ := filepath.Glob(filepath.Join(migrationsDir, version+"_*.sql"))
	return len(matches) > 0
}

// loadEntitySchema runs the app entry; gebweb.cli and gebweb.serve write the schema instead of serving.
func loadEntitySchema(entry string) ([]entityTable, error) {
	if !fileExists(entry) {
		return nil, fmt.Errorf("entry %s not found (pass --entry)", entry)
	}
	out, err := os.CreateTemp("", "gebweb-entities-*.json")
	if err != nil {
		return nil, err
	}
	outPath := out.Name()
	out.Close()
	os.Remove(outPath)
	defer os.Remove(outPath)
	cmd := exec.Command("geblang", entry)
	cmd.Env = append(os.Environ(), "GEBWEB_ENTITY_SCHEMA="+outPath)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("running %s: %w", entry, err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("%s did not call gebweb.cli or gebweb.serve, so no entities were reported", entry)
	}
	var tables []entityTable
	if err := json.Unmarshal(raw, &tables); err != nil {
		return nil, fmt.Errorf("reading the entity schema: %w", err)
	}
	return tables, nil
}

func dialectOf(db *sql.DB) sqlDialect {
	switch db.Driver().(type) {
	case *stdlib.Driver:
		return dialectPostgres
	case *mysql.MySQLDriver:
		return dialectMySQL
	}
	return dialectSQLite
}

func introspect(db *sql.DB, dialect sqlDialect) ([]introspectRow, error) {
	switch dialect {
	case dialectPostgres:
		return queryIntrospectRows(db, `SELECT table_name, column_name,
CASE WHEN data_type = 'character varying' AND character_maximum_length IS NOT NULL THEN 'varchar(' || character_maximum_length || ')'
     WHEN data_type = 'numeric' AND numeric_precision IS NOT NULL THEN 'numeric(' || numeric_precision || ',' || numeric_scale || ')'
     ELSE data_type END,
is_nullable = 'YES'
FROM information_schema.columns c
WHERE table_schema = current_schema()
  AND EXISTS (SELECT 1 FROM information_schema.tables t WHERE t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE')
ORDER BY table_name, ordinal_position`)
	case dialectMySQL:
		return queryIntrospectRows(db, `SELECT c.TABLE_NAME, c.COLUMN_NAME, c.COLUMN_TYPE, c.IS_NULLABLE = 'YES'
FROM information_schema.COLUMNS c JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
WHERE c.TABLE_SCHEMA = DATABASE() AND t.TABLE_TYPE = 'BASE TABLE'
ORDER BY c.TABLE_NAME, c.ORDINAL_POSITION`)
	}
	names, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, err
	}
	var tables []string
	for names.Next() {
		var n string
		if err := names.Scan(&n); err != nil {
			names.Close()
			return nil, err
		}
		tables = append(tables, n)
	}
	names.Close()
	var out []introspectRow
	for _, table := range tables {
		rows, err := db.Query(`SELECT name, type, "notnull", pk FROM pragma_table_info(?)`, table)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var col, typ string
			var notNull, pk int
			if err := rows.Scan(&col, &typ, &notNull, &pk); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, introspectRow{Table: table, Column: col, Type: typ, Nullable: notNull == 0 && pk == 0})
		}
		rows.Close()
	}
	return out, nil
}

func queryIntrospectRows(db *sql.DB, query string) ([]introspectRow, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []introspectRow
	for rows.Next() {
		var r introspectRow
		if err := rows.Scan(&r.Table, &r.Column, &r.Type, &r.Nullable); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func liveTables(rows []introspectRow) map[string]liveTable {
	out := map[string]liveTable{}
	for _, r := range rows {
		t := out[r.Table]
		t.Name = r.Table
		t.Columns = append(t.Columns, liveColumn{Name: r.Column, Type: r.Type, Nullable: r.Nullable})
		out[r.Table] = t
	}
	return out
}

func ignoredTable(name string, patterns []string) bool {
	if strings.HasPrefix(name, "gebweb_") || strings.HasPrefix(name, "geblang_") || strings.HasPrefix(name, "sqlite_") {
		return true
	}
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

func diffSchema(dialect sqlDialect, entities []entityTable, live map[string]liveTable, ignore []string) schemaDiff {
	d := schemaDiff{dialect: dialect}
	known := map[string]bool{}
	var adds, reviews []diffChange
	for _, e := range entities {
		known[e.Table] = true
		t, exists := live[e.Table]
		if !exists {
			d.changes = append(d.changes, createTableChange(dialect, e))
			if e.Search != nil {
				if c := searchChange(dialect, e, nil); c.summary != "" {
					d.changes = append(d.changes, c)
				}
			}
			continue
		}
		have := map[string]liveColumn{}
		for _, c := range t.Columns {
			have[c.Name] = c
		}
		wanted := map[string]bool{}
		for _, col := range orderedColumns(e) {
			wanted[col.Column] = true
			lc, ok := have[col.Column]
			if !ok {
				c := addColumnChange(dialect, e.Table, col)
				if c.review != "" {
					reviews = append(reviews, c)
				} else {
					adds = append(adds, c)
				}
				continue
			}
			if !typeCompatible(dialect, col, lc.Type) {
				reviews = append(reviews, typeChange(dialect, e.Table, col, lc))
			}
			if !col.ID && col.Nullable != lc.Nullable {
				reviews = append(reviews, nullabilityChange(dialect, e.Table, col, lc))
			}
		}
		for _, lc := range t.Columns {
			if !wanted[lc.Name] {
				reviews = append(reviews, dropColumnChange(dialect, e.Table, e.Class, lc))
			}
		}
		if e.Search != nil || t.Search != nil {
			if c := searchChange(dialect, e, t.Search); c.summary != "" {
				if c.review != "" {
					reviews = append(reviews, c)
				} else {
					adds = append(adds, c)
				}
			}
		}
	}
	var extra []string
	for name := range live {
		if !known[name] && !ignoredTable(name, ignore) {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		reviews = append(reviews, diffChange{
			summary: "drop table " + name,
			review:  "table " + name + " has no @Entity class",
			up:      []string{"DROP TABLE " + quoteIdent(dialect, name) + ";"},
			down:    []string{"recreate " + name + " from its previous definition"},
		})
	}
	d.changes = append(d.changes, adds...)
	d.changes = append(d.changes, reviews...)
	return d
}

// orderedColumns puts the id first; reflection reports the other fields by name.
func orderedColumns(e entityTable) []entityColumn {
	var out []entityColumn
	for _, c := range e.Columns {
		if c.ID {
			out = append(out, c)
		}
	}
	for _, c := range e.Columns {
		if !c.ID {
			out = append(out, c)
		}
	}
	return out
}

func quoteIdent(dialect sqlDialect, ident string) string {
	if dialect == dialectMySQL {
		return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func isIntegerID(col entityColumn) bool {
	return col.ID && col.SQLType == nil && col.Type == "int"
}

func baseSQLType(dialect sqlDialect, col entityColumn) string {
	if col.SQLType != nil {
		return *col.SQLType
	}
	pick := func(sqlite, postgres, mysql string) string {
		switch dialect {
		case dialectPostgres:
			return postgres
		case dialectMySQL:
			return mysql
		}
		return sqlite
	}
	switch {
	case col.Kind == "json":
		return "TEXT"
	case col.Kind == "enum":
		if col.Enum == "int" {
			return pick("INTEGER", "BIGINT", "BIGINT")
		}
		return pick("TEXT", "TEXT", "VARCHAR(255)")
	}
	switch col.Type {
	case "int":
		return pick("INTEGER", "BIGINT", "BIGINT")
	case "float":
		return pick("REAL", "DOUBLE PRECISION", "DOUBLE")
	case "decimal":
		if col.Precision != nil {
			scale := 0
			if col.Scale != nil {
				scale = *col.Scale
			}
			return fmt.Sprintf("%s(%d, %d)", pick("NUMERIC", "NUMERIC", "DECIMAL"), *col.Precision, scale)
		}
		return pick("NUMERIC", "NUMERIC", "DECIMAL(38, 10)")
	case "string":
		if col.Length != nil {
			return fmt.Sprintf("VARCHAR(%d)", *col.Length)
		}
		if col.ID && dialect == dialectMySQL {
			return "VARCHAR(255)"
		}
		return "TEXT"
	case "bool":
		return "BOOLEAN"
	case "bytes":
		return pick("BLOB", "BYTEA", "LONGBLOB")
	case "datetime.Instant", "Instant":
		return pick("DATETIME", "TIMESTAMPTZ", "DATETIME(6)")
	}
	return "TEXT"
}

func columnDefinition(dialect sqlDialect, col entityColumn) string {
	name := quoteIdent(dialect, col.Column)
	if isIntegerID(col) {
		switch dialect {
		case dialectPostgres:
			return name + " BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY"
		case dialectMySQL:
			return name + " BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY"
		}
		return name + " INTEGER PRIMARY KEY AUTOINCREMENT"
	}
	def := name + " " + baseSQLType(dialect, col)
	if col.ID {
		return def + " NOT NULL PRIMARY KEY"
	}
	if !col.Nullable {
		def += " NOT NULL"
	}
	return def
}

func createTableChange(dialect sqlDialect, e entityTable) diffChange {
	var defs []string
	for _, col := range orderedColumns(e) {
		defs = append(defs, "    "+columnDefinition(dialect, col))
	}
	table := quoteIdent(dialect, e.Table)
	return diffChange{
		summary: "create table " + e.Table + " (" + e.Class + ")",
		up:      []string{"CREATE TABLE " + table + " (\n" + strings.Join(defs, ",\n") + "\n);"},
		down:    []string{"DROP TABLE " + table + ";"},
	}
}

// zeroDefault is the DEFAULT that lets existing rows take a new NOT NULL column; "" when the type has none.
func zeroDefault(dialect sqlDialect, col entityColumn) string {
	if col.SQLType != nil {
		return ""
	}
	if col.Kind == "json" {
		if strings.HasPrefix(col.Type, "list<") || strings.HasPrefix(col.Type, "set<") || strings.HasSuffix(col.Type, "[]") {
			return "'[]'"
		}
		return "'{}'"
	}
	if col.Kind != "scalar" {
		return ""
	}
	switch col.Type {
	case "int", "float", "decimal":
		return "0"
	case "string":
		return "''"
	case "bool":
		if dialect == dialectSQLite {
			return "0"
		}
		return "FALSE"
	}
	return ""
}

func addColumnChange(dialect sqlDialect, table string, col entityColumn) diffChange {
	t := quoteIdent(dialect, table)
	def := columnDefinition(dialect, col)
	c := diffChange{
		summary: "add column " + table + "." + col.Column,
		down:    []string{"ALTER TABLE " + t + " DROP COLUMN " + quoteIdent(dialect, col.Column) + ";"},
	}
	if col.ID {
		c.review = "the id column " + col.Column + " is missing; adding a primary key to an existing table needs a rebuild"
		c.up = []string{"ALTER TABLE " + t + " ADD COLUMN " + def + ";"}
		return c
	}
	if !col.Nullable && dialect != dialectMySQL {
		zero := zeroDefault(dialect, col)
		if zero == "" {
			c.review = col.Column + " is NOT NULL with no default for existing rows; add a DEFAULT or make the field nullable"
		} else {
			def += " DEFAULT " + zero
		}
	}
	c.up = []string{"ALTER TABLE " + t + " ADD COLUMN " + def + ";"}
	return c
}

func modifyColumnSQL(dialect sqlDialect, table, column, sqlType string, nullable bool) string {
	null := " NOT NULL"
	if nullable {
		null = " NULL"
	}
	return "ALTER TABLE " + quoteIdent(dialect, table) + " MODIFY COLUMN " + quoteIdent(dialect, column) + " " + sqlType + null + ";"
}

func sqliteRebuildNote(table string) string {
	return "SQLite cannot alter a column in place: rebuild " + table + " (create the new table, copy the rows, drop the old one, rename)"
}

func typeChange(dialect sqlDialect, table string, col entityColumn, lc liveColumn) diffChange {
	want := baseSQLType(dialect, col)
	c := diffChange{
		summary: fmt.Sprintf("change type of %s.%s from %s to %s", table, col.Column, lc.Type, want),
		review:  fmt.Sprintf("%s.%s is %s in the database but %s on the entity", table, col.Column, lc.Type, col.Type),
	}
	switch dialect {
	case dialectPostgres:
		t, n := quoteIdent(dialect, table), quoteIdent(dialect, col.Column)
		c.up = []string{"ALTER TABLE " + t + " ALTER COLUMN " + n + " TYPE " + want + " USING " + n + "::" + want + ";"}
		c.down = []string{"ALTER TABLE " + t + " ALTER COLUMN " + n + " TYPE " + lc.Type + " USING " + n + "::" + lc.Type + ";"}
	case dialectMySQL:
		c.up = []string{modifyColumnSQL(dialect, table, col.Column, want, lc.Nullable)}
		c.down = []string{modifyColumnSQL(dialect, table, col.Column, lc.Type, lc.Nullable)}
	default:
		c.up = []string{sqliteRebuildNote(table)}
		c.down = []string{sqliteRebuildNote(table)}
	}
	return c
}

func nullabilityChange(dialect sqlDialect, table string, col entityColumn, lc liveColumn) diffChange {
	verb := "make %s.%s NOT NULL"
	if col.Nullable {
		verb = "make %s.%s nullable"
	}
	c := diffChange{
		summary: fmt.Sprintf(verb, table, col.Column),
		review:  fmt.Sprintf("%s.%s nullability differs from the entity", table, col.Column),
	}
	switch dialect {
	case dialectPostgres:
		t, n := quoteIdent(dialect, table), quoteIdent(dialect, col.Column)
		set, drop := " SET NOT NULL;", " DROP NOT NULL;"
		if col.Nullable {
			set, drop = drop, set
		}
		c.up = []string{"ALTER TABLE " + t + " ALTER COLUMN " + n + set}
		c.down = []string{"ALTER TABLE " + t + " ALTER COLUMN " + n + drop}
	case dialectMySQL:
		c.up = []string{modifyColumnSQL(dialect, table, col.Column, lc.Type, col.Nullable)}
		c.down = []string{modifyColumnSQL(dialect, table, col.Column, lc.Type, lc.Nullable)}
	default:
		c.up = []string{sqliteRebuildNote(table)}
		c.down = []string{sqliteRebuildNote(table)}
	}
	return c
}

func dropColumnChange(dialect sqlDialect, table, class string, lc liveColumn) diffChange {
	t, n := quoteIdent(dialect, table), quoteIdent(dialect, lc.Name)
	def := n + " " + lc.Type
	if !lc.Nullable {
		def += " NOT NULL"
	}
	return diffChange{
		summary: "drop column " + table + "." + lc.Name,
		review:  "column " + lc.Name + " is not a field of " + class,
		up:      []string{"ALTER TABLE " + t + " DROP COLUMN " + n + ";"},
		down:    []string{"ALTER TABLE " + t + " ADD COLUMN " + def + ";"},
	}
}

// typeFamily groups a database column type the way the row mapper reads it.
func typeFamily(dialect sqlDialect, raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(t, p) {
				return true
			}
		}
		return false
	}
	switch {
	case t == "" && dialect == dialectSQLite:
		return "bytes"
	case has("bool") || (dialect == dialectMySQL && (strings.HasPrefix(t, "tinyint(1)") || t == "bit(1)")):
		return "bool"
	case has("interval"):
		return "text"
	case has("int", "serial"):
		return "integer"
	case has("json"):
		return "json"
	case has("char", "clob", "text", "uuid", "enum", "set("):
		return "text"
	case has("blob", "bytea", "binary"):
		return "bytes"
	case has("timestamp", "datetime", "date"):
		return "time"
	case has("real", "floa", "doub"):
		return "float"
	case has("dec", "num"):
		return "decimal"
	}
	return "unknown"
}

func typeCompatible(dialect sqlDialect, col entityColumn, liveType string) bool {
	family := typeFamily(dialect, liveType)
	if col.SQLType != nil {
		return family == typeFamily(dialect, *col.SQLType)
	}
	accept := func(families ...string) bool {
		for _, f := range families {
			if f == family {
				return true
			}
		}
		return false
	}
	switch col.Kind {
	case "json":
		return accept("json", "text")
	case "enum":
		if col.Enum == "int" {
			return accept("integer")
		}
		return accept("text")
	}
	switch col.Type {
	case "int":
		return accept("integer")
	case "bool":
		return accept("bool", "integer")
	case "float":
		return accept("float", "decimal")
	case "decimal":
		return accept("decimal", "text")
	case "string":
		return accept("text")
	case "bytes":
		return accept("bytes")
	case "datetime.Instant", "Instant":
		return accept("time", "text", "integer")
	}
	return true
}

func (d schemaDiff) render(now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "-- Generated by gebweb migrate diff at %s for %s.\n", now.Format(time.RFC3339), d.dialect)
	b.WriteString("-- Statements under \"review before enabling\" are destructive or change\n")
	b.WriteString("-- existing columns; they stay commented out until you enable them.\n\n")
	b.WriteString("-- +gebweb up\n")
	for _, c := range d.changes {
		writeStatements(&b, c, c.up)
	}
	b.WriteString("\n-- +gebweb down\n")
	for i := len(d.changes) - 1; i >= 0; i-- {
		writeStatements(&b, d.changes[i], d.changes[i].down)
	}
	return b.String()
}

func writeStatements(b *strings.Builder, c diffChange, stmts []string) {
	if c.review == "" {
		for _, s := range stmts {
			b.WriteString(s + "\n")
		}
		return
	}
	b.WriteString("-- review before enabling: " + c.review + "\n")
	for _, s := range stmts {
		for _, line := range strings.Split(s, "\n") {
			b.WriteString("-- " + line + "\n")
		}
	}
}
