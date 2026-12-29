// Package store opens the two files of forge-scout: its own, and the one of the
// accounts.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
)

// The names of the files.
const (
	Own      = "forge-scout"
	Accounts = "accounts"
)

// The folders below the data folder: the files, and their backups.
const (
	folder  = "sqlite-live"
	backups = "backups"
)

// maxBytes is how large the app's own file may grow.
const maxBytes = 512 << 20

// Files are the open files. One that does not open leaves the other usable.
type Files struct {
	Own, Accounts *sqlitestore.DB // nil where the file does not open
	set           *sqlitestore.Set
	broken        []Broken
	// New says that the files were made just now.
	New bool
}

// Broken is a file that does not open, and why.
type Broken struct {
	Err  error
	File string
}

// Open opens the files below data, or makes them where the app has never
// started there. Its error is one of the folder, the lock or an update; a file
// that does not open is in Broken. more are parts of the app's own file.
func Open(ctx context.Context, data, version string, logger *slog.Logger, more ...sqlitestore.Part) (*Files, error) {
	c := sqlitestore.Config{
		Dir: filepath.Join(data, folder), Version: version, Logger: logger,
		Files: []sqlitestore.File{
			{Name: Accounts, Parts: []sqlitestore.Part{accessdb.Part()}},
			{Name: Own, Parts: append(more, keep.Part)},
		},
	}
	f := &Files{}
	var err error
	f.set, err = sqlitestore.Open(ctx, c)
	if errors.Is(err, sqlitestore.ErrMissing) && neverStarted(data) {
		f.New = true
		f.set, err = sqlitestore.Create(ctx, c)
	}
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	f.Accounts = f.open(Accounts)
	if f.Own = f.open(Own); f.Own != nil {
		if err := f.Own.Limit(ctx, maxBytes); err != nil {
			return nil, errors.Join(fmt.Errorf("store: %w", err), f.Close(context.WithoutCancel(ctx)))
		}
	}
	return f, nil
}

func (f *Files) open(name string) *sqlitestore.DB {
	db, err := f.set.DB(name)
	if err != nil {
		f.broken = append(f.broken, Broken{File: name, Err: err})
		return nil
	}
	return db
}

// Broken are the files that do not open.
func (f *Files) Broken() []Broken { return f.broken }

// Close waits for what is under way and closes the files.
func (f *Files) Close(ctx context.Context) error { return f.set.Close(ctx) }

// neverStarted reports a data folder that holds neither a file of the store,
// the lock aside, nor a backup. A missing file alone is no first start: a
// disk that is not mounted looks the same.
func neverStarted(data string) bool {
	return empty(filepath.Join(data, folder), "lock") && !HasBackup(data)
}

// HasBackup reports a backup below data, or that nobody can tell.
func HasBackup(data string) bool { return !empty(filepath.Join(data, backups), "") }

// empty reports a folder that is missing or holds nothing but except.
func empty(dir, except string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	for _, e := range entries {
		if e.Name() != except {
			return false
		}
	}
	return true
}
