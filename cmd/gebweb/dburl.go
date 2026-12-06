package main

import "github.com/dwgebler/gebweb/internal/dburl"

// Per-repo import: the geblang monorepo imports geblang/pkg/dburl instead.
var (
	parseDatabaseURL = dburl.Parse
	sqlDriverName    = dburl.SQLDriverName
	scrubDBError     = dburl.ScrubError
)

type databaseSpec = dburl.Spec
