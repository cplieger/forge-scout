package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/cplieger/access/door"
	"github.com/cplieger/bolttable/v2/copies"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/api"
	"github.com/cplieger/go/core/sealed"
	copycalls "github.com/cplieger/go/parts/copies"
	"github.com/cplieger/go/parts/jobs"
	"github.com/cplieger/go/parts/stopped"
	"github.com/cplieger/go/process/command"
	"github.com/cplieger/go/process/job"
	"github.com/cplieger/go/process/problem"
)

const (
	copyKind   = "copy"
	copyFailed = "copy_failed"

	appFile      = "app.db"
	accountsFile = "accounts.db"
)

var copyProblem = problem.ProblemKind{
	Code: copyFailed, Grave: true, Where: "copies.list",
	About: "The daily copy of the data could not be made, so the newest one gets older. The log says why: most often the folder cannot be written or the disk is full. It is tried again every hour.",
}

func (s *settings) file(name string) string { return filepath.Join(s.data, name) }

// set are the copies in the folder the settings name.
func (s *settings) set(stores ...copies.Store) *copies.Set {
	return &copies.Set{App: appName, Version: version, Folder: s.copies, Stores: stores}
}

// copying is the job that makes a copy each night. When it fails, that is an
// open problem until one is made.
func copying(set *copies.Set, problems *problem.List) job.Kind {
	return job.Kind{
		Name: copyKind, Cadence: job.Daily(3, 30, time.UTC).Retry(time.Hour), Limit: time.Hour, Keep: 10,
		Work: func(ctx context.Context, _ *job.Run) error {
			_, err := set.Make(ctx)
			switch {
			case err == nil:
				problems.Clear(copyFailed, "")
			case ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded):
				problems.Set(copyFailed, "", nil)
			}
			return err
		},
	}
}

// copyCalls are the calls about copies.
func (s *scout) copyCalls(set *copies.Set, log *slog.Logger) []api.Call {
	return append(copycalls.Calls(copycalls.Config{Set: set, DB: s.db, Restart: func() { s.restart() }, Log: log}),
		jobs.Start(s.runner, copyKind, "/api/copies", copycalls.Make.Name, "Makes a copy of all data now, beside the one of each night. The keys of your sites lie in it in readable form.",
			func(context.Context, struct{}) (string, any, error) { return "", nil, nil }))
}

// stoppedCommands are the commands that need the app stopped.
func stoppedCommands(set *settings) []command.Stopped {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return []command.Stopped{
		stopped.Restore("restore", "Puts the data of a copy in the place of the app's: sites, their keys and the numbers per day. Without a name it lists the copies.", set.set(), stopped.File{
			Name: appFile,
			Restore: func(ctx context.Context, from string) error {
				key, err := keyForRestore(set.data, log)
				if err != nil {
					return err
				}
				return store.Restore(ctx, set.file(appFile), from, key.Sealer(), version, log)
			},
		}),
		stopped.Restore("restore-accounts", "Puts the people and keys of a copy in the place of the app's. Nobody can sign in afterwards until you wake them: the app's log says how.", set.set(), stopped.File{
			Name: accountsFile,
			Restore: func(ctx context.Context, from string) error {
				key, err := keyForRestore(set.data, log)
				if err != nil {
					return err
				}
				return door.RestoreFile(ctx, set.file(accountsFile), from, key.Sealer(), log)
			},
		}),
		stopped.GoBack("go-back", "Goes back to the data from before the last update, for the version of the app before it. What was saved since is lost.", set.file(appFile), set.file(accountsFile)),
	}
}

// keyForRestore is the key file, a new one where it is lost: a copy needs none.
// Data that lies there already does need the lost one.
func keyForRestore(data string, log *slog.Logger) (*sealed.KeyFile, error) {
	key, err := openKey(data)
	if !errors.Is(err, fs.ErrNotExist) {
		return key, err
	}
	log.Warn("the key file was missing and a new one is made. It opens none of the old data, so bring both back before you start the app: restore and restore-accounts", "file", keyFile(data))
	return sealed.CreateKeyFile(keyFile(data))
}
