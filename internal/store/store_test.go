package store_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/sqlitestore/backup"
)

func open(t *testing.T, data string) (*store.Files, error) {
	t.Helper()
	return store.Open(t.Context(), &store.Config{Data: data, Version: "4.0.0", Logger: slog.New(slog.DiscardHandler)})
}

func TestWhereTheAppHasNeverStarted(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		fails bool
	}{
		"an empty folder":     {},
		"a lock alone":        {files: []string{"sqlite-live/lock"}},
		"a restore refused":   {files: []string{"sqlite-live/lock", "sqlite-live/restore.lock"}},
		"a backup":            {files: []string{"backups/forge-scout-20261227T010000Z.db"}},
		"a log without files": {files: []string{"sqlite-live/forge-scout.db-wal"}, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			data := t.TempDir()
			for _, f := range tc.files {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(data, f)), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(data, f), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s, err := open(t, data)
			if (err != nil) != tc.fails {
				t.Fatalf("Open = %v, want an error %v", err, tc.fails)
			}
			if err == nil {
				if err := s.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				again, err := open(t, data)
				if err != nil {
					t.Fatal(err)
				}
				if err := again.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAFileThatDoesNotOpenLeavesTheOther(t *testing.T) {
	data := t.TempDir()
	f, err := open(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "sqlite-live", "forge-scout.db"), []byte("no database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err = open(t, data); err != nil {
		t.Fatalf("Open with a damaged file = %v, want the files that open", err)
	}
	t.Cleanup(func() { _ = f.Close(t.Context()) })
	if f.Accounts == nil || f.Own != nil {
		t.Errorf("accounts %v, own %v, want the accounts alone", f.Accounts, f.Own)
	}
	if b := f.Broken(); len(b) != 1 || b[0].File != store.Own || b[0].Err == nil {
		t.Errorf("Broken = %+v, want the app's own file and why", b)
	}
}

// TestTheBackupsOnAMountAreASign holds the sign of a lost store beside the names that backups
// really get. Without it a new server takes itself for a new forge-scout, and anybody sets it up.
func TestTheBackupsOnAMountAreASign(t *testing.T) {
	data := t.TempDir()
	f, err := open(t, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close(context.WithoutCancel(t.Context())) })
	if _, err = f.Backups.Run(t.Context(), backup.ByHand, ""); err != nil {
		t.Fatal(err)
	}
	made, err := filepath.Glob(filepath.Join(data, "backups", "*.db"))
	if err != nil || len(made) != 2 {
		t.Fatalf("the backups = %v, %v, want one of each file", made, err)
	}
	for _, folder := range []string{"", "nas"} {
		for _, m := range made {
			on := filepath.Join(store.Place, folder, filepath.Base(m))
			if !slices.ContainsFunc(f.Config.Signs, func(sign string) bool { is, _ := filepath.Match(sign, on); return is }) {
				t.Errorf("%s is no sign, want one of %v to name it", on, f.Config.Signs)
			}
		}
	}
}
