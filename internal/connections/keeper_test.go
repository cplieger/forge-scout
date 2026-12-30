package connections

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/creds/credstest"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

func keys(t *testing.T) *sealed.Sealer {
	t.Helper()
	k, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.Close() })
	if err := k.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	return k.Sealer()
}

func TestTheStoreKeepsTokens(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	credstest.TestKeeper(t, func(t *testing.T) credstest.Subject {
		dir, sealer := filepath.Join(t.TempDir(), "live"), keys(t)
		c := sqlitestore.Config{Dir: dir, Version: "test", Logger: quiet, Files: []sqlitestore.File{{Name: "test", Parts: []sqlitestore.Part{keep.Part}}}}
		set, err := sqlitestore.Create(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		var s *Service
		over := func() error {
			db, err := set.DB("test")
			if err != nil {
				return err
			}
			s, err = New(&Config{Store: keep.New(db), Keys: sealer, Logger: quiet})
			return err
		}
		if err := over(); err != nil {
			t.Fatal(err)
		}
		var undo func()
		return credstest.Subject{
			Keeper: keeper{s},
			Put: func(ctx context.Context, key string, v creds.Stored) error {
				token, err := s.seal(key, &v)
				if err != nil {
					return err
				}
				was, err := s.store.ConnectionAt(ctx, key)
				if err != nil && !errors.Is(err, keep.ErrNoConnection) {
					return err
				}
				return s.store.SaveConnection(ctx, &keep.Connection{Key: key, Kind: "github", Web: "https://github.com", Binding: v.Binding, Token: token}, was.Binding)
			},
			Remove: func(ctx context.Context, key string) error {
				was, err := s.store.ConnectionAt(ctx, key)
				if err != nil {
					return err
				}
				_, err = s.store.RemoveConnection(ctx, key, was.Binding)
				return err
			},
			Spoil: func(ctx context.Context, key string) error {
				return s.store.DB().Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
					_, err := tx.ExecContext(ctx, `update connections set token = null where key = ?`, key)
					return err
				})
			},
			FailSaves: func(fail bool) error {
				if undo != nil {
					undo()
					undo = nil
				}
				if fail {
					undo = storetest.RefuseSaves(t, s.store.DB(), sqlitestore.ErrFull)
				}
				return nil
			},
			Reopen: func() (creds.Keeper, error) {
				if err := set.Close(t.Context()); err != nil {
					return nil, err
				}
				if set, err = sqlitestore.Open(t.Context(), c); err != nil {
					return nil, err
				}
				err = over()
				return keeper{s}, err
			},
			Bytes: func() (all []byte, err error) {
				err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					b, err := os.ReadFile(p)
					all = append(append(all, '\n'), b...)
					return err
				})
				return bytes.Clone(all), err
			},
			Close: func() error { return set.Close(context.WithoutCancel(t.Context())) },
		}
	})
}

// TestATokenOpensOnlyInItsOwnRow puts one connection's sealed token into other
// rows.
func TestATokenOpensOnlyInItsOwnRow(t *testing.T) {
	s := &Service{keys: keys(t)}
	token, err := s.seal("home", &creds.Stored{Text: masked.NewSecret("test-token"), Binding: 7})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		row   keep.Connection
		opens bool
	}{
		"its own":            {row: keep.Connection{Key: "home", Binding: 7}, opens: true},
		"another connection": {row: keep.Connection{Key: "work", Binding: 7}},
		"an older binding":   {row: keep.Connection{Key: "home", Binding: 6}},
	} {
		tc.row.Token = token
		if text, ok := s.open(&tc.row); ok != tc.opens || ok && text.Reveal() != "test-token" {
			t.Errorf("%s: opened %v, want %v", name, ok, tc.opens)
		}
	}
}

func TestPlainHTTPStaysAtHome(t *testing.T) {
	for host, home := range map[string]bool{
		"192.168.1.5": true, "10.0.0.1": true, "[fd00::1]": true, "127.0.0.1": true, "gitea": true, "git.lan": true, "git.home.arpa.": true, "GIT.Local": true,
		"example.com": false, "8.8.8.8": false, "[2001:4860::8888]": false, "lan.example.com": false, "local.": true, "": false,
	} {
		for _, allowed := range []bool{true, false} {
			d, err := draft(t.Context(), "", &Request{WebURL: Address("http://" + host + "/git"), HomeNetwork: allowed})
			if ok := err == nil && d.Reach.PlaintextHTTP; ok != (home && allowed) {
				t.Errorf("http://%s, home network allowed %v: sent there %v, want %v", host, allowed, ok, home && allowed)
			}
		}
	}
	if _, err := draft(t.Context(), "", &Request{WebURL: "https://git.example.com", APIURL: "http://git.example.com/api", HomeNetwork: true}); err == nil {
		t.Error("a second address over plain HTTP outside is taken")
	}
}
