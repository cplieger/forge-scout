// Package keep is forge-scout's own file, forge-scout.db: its tables and every
// query on them. FS-V4 puts it in the place of internal/store.
package keep

import (
	"context"
	"database/sql"
	_ "embed" // the tables
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// file is the name of the app's own file, and folder where it lies.
const (
	file   = "forge-scout"
	folder = "sqlite-live"
)

// maxBytes is how large the file may grow.
const maxBytes = 512 << 20

//go:embed tables.sql
var tables string

// Part is the app's own tables.
var Part = sqlitestore.Part{
	Name:  "app",
	Steps: []sqlitestore.Step{{SQL: tables}},
	// What a reading gives again.
	NoBackup: []string{"repositories", "repository_owners", "items", "ended", "item_labels", "kept", "reads", "runs", "run_walks", "workflows", "findings", "waiting", "usage"},
}

// Store is the open file.
type Store struct {
	set *sqlitestore.Set
	db  *sqlitestore.DB
}

// Open opens the files below data, or makes them where the app has never
// started there. A file that does not open is an error here.
func Open(ctx context.Context, data, version string, logger *slog.Logger) (*Store, error) {
	c := sqlitestore.Config{
		Dir: filepath.Join(data, folder), Version: version, Logger: logger,
		Files: []sqlitestore.File{{Name: file, Parts: []sqlitestore.Part{Part}}},
	}
	set, err := sqlitestore.Open(ctx, c)
	if errors.Is(err, sqlitestore.ErrMissing) && neverStarted(data) {
		set, err = sqlitestore.Create(ctx, c)
	}
	if err != nil {
		return nil, fmt.Errorf("keep: %w", err)
	}
	db, err := set.DB(file)
	if err == nil {
		err = db.Limit(ctx, maxBytes)
	}
	if err != nil {
		_ = set.Close(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("keep: %w", err)
	}
	return &Store{set: set, db: db}, nil
}

// neverStarted reports a data folder that holds neither a file of the store,
// the lock aside, nor a backup. A missing file alone is no first start: a
// disk that is not mounted looks the same.
func neverStarted(data string) bool {
	for _, dir := range []string{folder, "backups"} {
		entries, err := os.ReadDir(filepath.Join(data, dir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false
		}
		for _, e := range entries {
			if dir != folder || e.Name() != "lock" {
				return false
			}
		}
	}
	return true
}

// Close waits for what is under way and closes the file.
func (s *Store) Close(ctx context.Context) error { return s.set.Close(ctx) }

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
