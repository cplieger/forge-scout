// Package store opens forge-scout's SQLite files and says which one does not open,
// and has their backups.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
)

// The names of the files.
const (
	Own      = "forge-scout"
	Accounts = "accounts"
)

const (
	// folder is that of the files below the data folder, and backups that of their
	// backups.
	folder  = "sqlite-live"
	backups = "backups"
	// Place is the folder below which a person chooses another one for the backups.
	Place = "/backups"
)

// Config is what the files are opened with.
type Config struct {
	Logger *slog.Logger
	// KeyID names the key that seals what is secret, "" while there is none.
	KeyID func() string
	// Changed hears that the backups stand differently.
	Changed       func()
	Data, Version string
	// Parts are more of the app's own file.
	Parts []sqlitestore.Part
}

func (c *Config) files() sqlitestore.Config {
	return sqlitestore.Config{
		Dir: filepath.Join(c.Data, folder), Version: c.Version, Logger: c.Logger,
		Files: []sqlitestore.File{
			{Name: Accounts, Parts: []sqlitestore.Part{accessdb.Part()}},
			{Name: Own, Parts: append(c.Parts, keep.Part)},
		},
	}
}

// everything keeps each backup. Until the settings say how many a person keeps none
// goes: where a file is damaged, they may never say it.
var everything = backup.Keep{Nightly: math.MaxInt32, ByHand: math.MaxInt32, ByKey: math.MaxInt32}

// Backups is how the backups are made, also for the command on the server.
func (c *Config) Backups() backup.Config {
	return backup.Config{
		Store: c.files(), App: "forge-scout", Dir: filepath.Join(c.Data, backups), Keep: map[string]backup.Keep{Accounts: everything, Own: everything},
		KeyID: c.KeyID, Changed: c.Changed, Logger: c.Logger,
	}
}

// Files are the open files. One that does not open leaves the other usable.
type Files struct {
	Own, Accounts *sqlitestore.DB // nil where the file does not open
	Backups       *backup.Backups
	// Config is what they are opened with, and Dir the folder of the backups that is
	// forge-scout's own.
	Config sqlitestore.Config
	Dir    string
	set    *sqlitestore.Set
	broken []Broken
	// New says that the files were made just now.
	New bool
}

// Broken is a file that does not open, and why.
type Broken struct {
	Err  error
	File string
}

// Closed are the files of c before anything is opened or made.
func Closed(c *Config) (*Files, error) {
	made := c.Backups()
	f := &Files{Config: made.Store, Dir: made.Dir}
	made.Open = f.Set
	var err error
	if f.Backups, err = backup.New(made); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return f, nil
}

// Open brings back what a person has asked for, and opens the files, or makes them
// where forge-scout has never started or has lost them. Its error is one of the
// folder, the lock or an update; a file that does not open is in Broken.
func Open(ctx context.Context, c *Config) (*Files, error) {
	f, err := Closed(c)
	if err != nil {
		return nil, err
	}
	if err = f.Backups.CarryOut(ctx); err != nil {
		c.Logger.Error("store.restore.failed", "error", err)
	}
	set, err := sqlitestore.Open(ctx, f.Config)
	if errors.Is(err, sqlitestore.ErrMissing) && empty(f.Config.Dir, "lock", "restore.lock") {
		f.New = true
		if found, failed := f.Backups.List(ctx); failed != nil || len(found.Backups) > 0 {
			c.Logger.Warn("store.data.missing", "backups", len(found.Backups), "error", failed,
				"detail", "the data is gone and backups are there: forge-scout begins anew, and a backup can be brought back once somebody has set it up")
		}
		set, err = sqlitestore.Create(ctx, f.Config)
	}
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	f.set = set
	f.Accounts, f.Own = f.open(Accounts), f.open(Own)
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

// Set are the open files as the backups take them.
func (f *Files) Set() *sqlitestore.Set { return f.set }

// Broken are the files that do not open.
func (f *Files) Broken() []Broken { return f.broken }

// Close waits for what is under way and closes the files.
func (f *Files) Close(ctx context.Context) error { return f.set.Close(ctx) }

// empty reports a folder that is missing or holds nothing but except. A single file
// that is missing is no first start: a disk that is not mounted looks the same.
func empty(dir string, except ...string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	for _, e := range entries {
		if !slices.Contains(except, e.Name()) {
			return false
		}
	}
	return true
}
