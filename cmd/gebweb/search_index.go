package main

import (
	"database/sql"
	"strings"
)

const searchColumn = "search_vector"

var ftsShadowSuffixes = []string{"_data", "_idx", "_content", "_docsize", "_config"}

type searchDDL struct {
	Up        []string `json:"up"`
	Down      []string `json:"down"`
	Signature string   `json:"signature"`
}

type entitySearch struct {
	Columns  []string   `json:"columns"`
	SQLite   *searchDDL `json:"sqlite"`
	Postgres *searchDDL `json:"postgres"`
}

func (s *entitySearch) forDialect(dialect sqlDialect) *searchDDL {
	switch dialect {
	case dialectSQLite:
		return s.SQLite
	case dialectPostgres:
		return s.Postgres
	}
	return nil
}

// liveSearch is an existing search index: the statements that drop it and recreate it as it is.
type liveSearch struct {
	signature string
	complete  bool
	drop      []string
	create    []string
}

func readLive(db *sql.DB, dialect sqlDialect) (map[string]liveTable, error) {
	rows, err := introspect(db, dialect)
	if err != nil {
		return nil, err
	}
	live := liveTables(rows)
	switch dialect {
	case dialectSQLite:
		err = attachSQLiteSearch(db, live)
	case dialectPostgres:
		err = attachPostgresSearch(db, live)
	}
	return live, err
}

func normalizeSQL(s string) string {
	return strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(s), ";")), " ")
}

func queryPairs(db *sql.DB, query string, args ...any) ([][2]string, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out = append(out, [2]string{a, b})
	}
	return out, rows.Err()
}

// attachSQLiteSearch removes virtual tables and their shadow tables from the live set and records each <table>_fts index on its table.
func attachSQLiteSearch(db *sql.DB, live map[string]liveTable) error {
	vtables, err := queryPairs(db, "SELECT name, sql FROM sqlite_master WHERE type = 'table' AND sql LIKE 'CREATE VIRTUAL TABLE%' ORDER BY name")
	if err != nil {
		return err
	}
	triggers, err := queryPairs(db, "SELECT name, sql FROM sqlite_master WHERE type = 'trigger' ORDER BY name")
	if err != nil {
		return err
	}
	triggerSQL := map[string]string{}
	for _, t := range triggers {
		triggerSQL[t[0]] = t[1]
	}
	for _, v := range vtables {
		name := v[0]
		delete(live, name)
		for _, suffix := range ftsShadowSuffixes {
			delete(live, name+suffix)
		}
	}
	for _, v := range vtables {
		name, create := v[0], v[1]
		base, ok := strings.CutSuffix(name, "_fts")
		t, exists := live[base]
		if !ok || !exists {
			continue
		}
		s := &liveSearch{signature: normalizeSQL(create), complete: true}
		s.create = append(s.create, create+";")
		for _, suffix := range []string{"_ai", "_ad", "_au"} {
			body, found := triggerSQL[name+suffix]
			if !found {
				s.complete = false
				continue
			}
			s.create = append(s.create, body+";")
			s.drop = append([]string{"DROP TRIGGER " + quoteIdent(dialectSQLite, name+suffix) + ";"}, s.drop...)
		}
		fts := quoteIdent(dialectSQLite, name)
		s.create = append(s.create, "INSERT INTO "+fts+" ("+fts+") VALUES ('rebuild');")
		s.drop = append(s.drop, "DROP TABLE "+fts+";")
		t.Search = s
		live[base] = t
	}
	return nil
}

// attachPostgresSearch moves each table's tsvector search column out of its columns and into its search index.
func attachPostgresSearch(db *sql.DB, live map[string]liveTable) error {
	rows, err := db.Query(`SELECT c.table_name, COALESCE(c.generation_expression, ''),
COALESCE(col_description(format('%I.%I', c.table_schema, c.table_name)::regclass, c.ordinal_position::int), ''),
COALESCE((SELECT i.indexdef FROM pg_indexes i WHERE i.schemaname = c.table_schema AND i.tablename = c.table_name AND i.indexname = c.table_name || '_search_idx'), '')
FROM information_schema.columns c
WHERE c.table_schema = current_schema() AND c.column_name = $1 AND c.udt_name = 'tsvector'`, searchColumn)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var table, expr, comment, indexDef string
		if err := rows.Scan(&table, &expr, &comment, &indexDef); err != nil {
			return err
		}
		t, ok := live[table]
		if !ok {
			continue
		}
		var kept []liveColumn
		for _, c := range t.Columns {
			if c.Name != searchColumn {
				kept = append(kept, c)
			}
		}
		t.Columns = kept
		t.Search = postgresLiveSearch(table, expr, comment, indexDef)
		live[table] = t
	}
	return rows.Err()
}

func postgresLiveSearch(table, expr, comment, indexDef string) *liveSearch {
	tq, cq := quoteIdent(dialectPostgres, table), quoteIdent(dialectPostgres, searchColumn)
	s := &liveSearch{signature: comment, complete: expr != "" && indexDef != ""}
	def := "ALTER TABLE " + tq + " ADD COLUMN " + cq + " tsvector"
	if expr != "" {
		def += " GENERATED ALWAYS AS (" + expr + ") STORED"
	}
	s.create = append(s.create, def+";")
	if indexDef != "" {
		s.drop = append(s.drop, "DROP INDEX "+quoteIdent(dialectPostgres, table+"_search_idx")+";")
		s.create = append(s.create, indexDef+";")
	}
	if comment != "" {
		s.create = append(s.create, "COMMENT ON COLUMN "+tq+"."+cq+" IS '"+strings.ReplaceAll(comment, "'", "''")+"';")
	}
	s.drop = append(s.drop, "ALTER TABLE "+tq+" DROP COLUMN "+cq+";")
	return s
}

func (s *liveSearch) matches(want *searchDDL, dialect sqlDialect) bool {
	if !s.complete {
		return false
	}
	if dialect == dialectSQLite {
		return s.signature == normalizeSQL(want.Signature)
	}
	return s.signature == want.Signature
}

// searchChange creates, rebuilds or drops a table's search index; a zero change when it is current or unsupported.
func searchChange(dialect sqlDialect, e entityTable, have *liveSearch) diffChange {
	if e.Search == nil {
		return diffChange{
			summary: "drop search index for " + e.Table,
			review:  e.Class + " is not @Searchable, but " + e.Table + " has a search index",
			up:      have.drop,
			down:    have.create,
		}
	}
	want := e.Search.forDialect(dialect)
	if want == nil {
		return diffChange{}
	}
	if have == nil {
		return diffChange{summary: "create search index for " + e.Table, up: want.Up, down: want.Down}
	}
	if have.matches(want, dialect) {
		return diffChange{}
	}
	return diffChange{
		summary: "rebuild search index for " + e.Table,
		review:  "the search index of " + e.Table + " does not match @Searchable on " + e.Class,
		up:      append(append([]string{}, have.drop...), want.Up...),
		down:    append(append([]string{}, want.Down...), have.create...),
	}
}

func searchWarnings(dialect sqlDialect, entities []entityTable) []string {
	var out []string
	for _, e := range entities {
		if e.Search != nil && e.Search.forDialect(dialect) == nil {
			out = append(out, "full-text search is not supported on "+string(dialect)+": no search index for "+e.Class+" ("+e.Table+")")
		}
	}
	return out
}
