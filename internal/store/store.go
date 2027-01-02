// Package store opens forge-scout's SQLite files and says which one does not open,
// and has their backups.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"path/filepath"

	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/sqlitestore/settings"
)

// The names of the files.
const (
	Own      = keep.File
	Accounts = "accounts"
)

const (
	// app begins the name of each backup.
	app = "forge-scout"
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
	Changed func()
	// KeepAll says that no backup goes now, whatever number the settings have.
	KeepAll func() bool
	// KeyGone says that the key file is not in its place while forge-scout may still have the key.
	KeyGone       func() bool
	Data, Version string
	// Signs are files that say that there was a store before, such as the one with the key.
	// The backups are signs without being named here.
	Signs []string
	// Settings are in the app's own file, and SignIn, those of the sign-in, in that of the
	// accounts. A command that brings a backup back ends with both.
	Settings, SignIn *settings.Settings
}

func (c *Config) files() sqlitestore.Config {
	return sqlitestore.Config{
		Dir: filepath.Join(c.Data, folder), Version: c.Version, Logger: c.Logger,
		Signs: append([]string{filepath.Join(Place, app+"-*.db"), filepath.Join(Place, "*", app+"-*.db")}, c.Signs...),
		Files: []sqlitestore.File{
			{Name: Accounts, Parts: []sqlitestore.Part{accessdb.Part(), c.SignIn.Part()}},
			{Name: Own, Parts: append([]sqlitestore.Part{c.Settings.Part()}, keep.Parts()...)},
		},
	}
}

// everything keeps each backup. Until the settings say how many a person keeps none
// goes: where a file is damaged, they may never say it.
var everything = backup.Keep{Nightly: math.MaxInt32, ByHand: math.MaxInt32, ByKey: math.MaxInt32}

// OnServer is what a person types before "store" on the server: the image has no shell, and a
// backup comes back only while forge-scout is stopped.
const OnServer = "docker compose run --rm forge-scout"

// Backups is how the backups are made, also for the command on the server.
func (c *Config) Backups() backup.Config {
	return backup.Config{
		Store: c.files(), App: app, Program: OnServer, Dir: filepath.Join(c.Data, backups), Keep: map[string]backup.Keep{Accounts: everything, Own: everything},
		KeyID: c.KeyID, Changed: c.Changed, KeepAll: c.KeepAll, KeyGone: c.KeyGone, Settings: map[string]*settings.Settings{Own: c.Settings, Accounts: c.SignIn}, Logger: c.Logger,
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
	if errors.Is(err, sqlitestore.ErrMissing) {
		f.New = true
		set, err = sqlitestore.Create(ctx, f.Config)
	}
	if errors.Is(err, sqlitestore.ErrLost) || errors.Is(err, sqlitestore.ErrSilent) {
		left, failed := sqlitestore.Left(ctx, f.Config)
		c.Logger.Error("store.data.missing", "found", left, "error", failed,
			"detail", "there is no data, and a backup or the key file is still there, or a folder for backups does not answer. Look first whether the right disk is mounted. If it is, stop forge-scout and bring a backup back with store restore, before anybody creates an account")
		set, err = sqlitestore.CreateAnew(ctx, f.Config)
	}
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	f.set = set
	f.Accounts, f.Own = f.open(Accounts), f.open(Own)
	return f, nil
}

// Unreadable says that the file called name opens and cannot be read, which is the same to
// everybody as one that does not open.
func (f *Files) Unreadable(name string, err error) {
	f.broken = append(f.broken, Broken{File: name, Err: err})
	if name == Own {
		f.Own = nil
	} else {
		f.Accounts = nil
	}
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
