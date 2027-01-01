// Package backups is who may see, make and bring back the backups of forge-scout.
package backups

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/backupapi"
)

// Config is what the calls stand on.
type Config struct {
	Files *store.Files
	// Section is that of the settings.
	Section *settings.Section[backupapi.Settings]
	// Who names the person behind a request, and Restart begins to end forge-scout, so
	// that its next start brings the backup back.
	Who     func(ctx context.Context) string
	Restart func()
	// Note says what a restart cuts now, or nothing.
	Note func(ctx context.Context) (string, error)
	// Write has an entry in the security log before somebody does something to a backup.
	Write func(ctx context.Context, asks, about string) error
	// Zone is where the hour of the nightly one is.
	Zone   func() *time.Location
	Logger *slog.Logger
}

// Calls are the calls over the backups.
func Calls(c *Config) (*backupapi.Calls, error) {
	calls, err := backupapi.New(backupapi.Config{
		Backups: c.Files.Backups, Open: c.Files.Set, Store: c.Files.Config, Dir: c.Files.Dir, Place: store.Place,
		Section: c.Section, SettingsFile: store.Own, Who: c.Who, Restart: c.Restart, RestartNote: c.Note, Changes: wire.ListBackups,
		Before: func(ctx context.Context, a backupapi.Act) error { //nolint:gocritic // hugeParam: the library's own form
			c.Logger.Info("backups.change.asked", "what", a.Does, "by", c.Who(ctx), "backup", a.Run, "state", a.State, "folder", a.Folder)
			return c.Write(ctx, "backup_"+string(a.Does), cmp.Or(string(a.Run), string(a.State), string(a.Folder)))
		},
		Read: wire.Right(access.RightView), Make: wire.Right(access.RightSettings), Settings: wire.Right(access.RightSettings), Restore: wire.Replacing(access.RightUsers), Setup: accesswire.SetupAccess(), Zone: c.Zone,
		Counts: map[string]backupapi.Table{
			"connections": {File: store.Own, Table: "connections"},
			"mutes":       {File: store.Own, Table: "needs_mutes"},
			"actions":     {File: store.Own, Table: "actions"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("backups: %w", err)
	}
	return calls, nil
}
