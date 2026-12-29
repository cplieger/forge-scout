// Package keep is forge-scout's own tables and every query on them.
package keep

import (
	"database/sql"
	_ "embed" // the tables
	"time"

	"github.com/cplieger/go/sqlitestore"
)

//go:embed tables.sql
var tables string

// Part is the app's own tables.
var Part = sqlitestore.Part{
	Name:   "app",
	Steps:  []sqlitestore.Step{{SQL: tables}},
	Secret: []string{"connections.token"},
	// What a reading gives again.
	NoBackup: []string{"repositories", "repository_owners", "items", "ended", "item_labels", "kept", "reads", "runs", "run_walks", "workflows", "findings", "waiting", "usage"},
}

// Store is the app's own file.
type Store struct{ db *sqlitestore.DB }

// New is the store over db, which has Part.
func New(db *sqlitestore.DB) *Store { return &Store{db: db} }

// DB is the file, for its health and its backups.
func (s *Store) DB() *sqlitestore.DB { return s.db }

// millis is t as it is stored, null for a time nobody told.
func millis(t time.Time) sql.NullInt64 {
	return sql.NullInt64{Int64: t.UnixMilli(), Valid: !t.IsZero()}
}

func timeOf(ms sql.NullInt64) time.Time {
	if !ms.Valid {
		return time.Time{}
	}
	return time.UnixMilli(ms.Int64).UTC()
}
