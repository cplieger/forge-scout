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
			s, err = New(&Config{Store: keep.New(db), Keys: sealer, Logger: quiet, KeyGone: func() bool { return false }})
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
	s := &Service{keys: keys(t), keyGone: func() bool { return false }}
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
			d, err := draftOf(&Request{WebURL: Address("http://" + host + "/git"), HomeNetwork: allowed})
			if ok := err == nil && d.Reach.PlaintextHTTP; ok != (home && allowed) {
				t.Errorf("http://%s, home network allowed %v: sent there %v, want %v", host, allowed, ok, home && allowed)
			}
		}
	}
	if _, err := draftOf(&Request{WebURL: "https://git.example.com", APIURL: "http://git.example.com/api", HomeNetwork: true}); err == nil {
		t.Error("a second address over plain HTTP outside is taken")
	}
}

// TestWhichAppASignInAsksFor connects a site with the number of its App: whoever comes
// after signs in with that one, and at another site with none.
func TestWhichAppASignInAsksFor(t *testing.T) {
	s := &Service{store: keep.New(storetest.DB(t, keep.Parts()...)), keyGone: func() bool { return false }}
	for _, c := range []keep.Connection{
		{Key: "hub", Kind: "github", Web: "https://github.com", Client: "Iv23li-ours"}, {Key: "second", Kind: "github", Web: "https://github.com"}, {Key: "lab", Kind: "gitlab", Web: "https://git.example"},
	} {
		if err := s.store.SaveConnection(t.Context(), &c, 0); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		r      Request
		client string
		scopes int
	}{
		"the site's":              {Request{Kind: "github", WebURL: "https://github.com/"}, "Iv23li-ours", 3},
		"another one":             {Request{Kind: "github", WebURL: "https://github.com", ClientID: "Iv23li-new"}, "Iv23li-new", 3},
		"a site without one":      {Request{Kind: "gitlab", WebURL: "https://git.example"}, "", 1},
		"a site nobody has added": {Request{Kind: "gitlab", WebURL: "https://gitlab.com", ClientID: "a1b2"}, "a1b2", 1},
	} {
		if g, err := s.grant(t.Context(), "", &tc.r); err != nil || g.ClientID != tc.client || len(g.Scopes) != tc.scopes {
			t.Errorf("%s: grant = %+v, %v, want %q", name, g, err, tc.client)
		}
	}
	if c, err := s.store.ConnectionAt(t.Context(), "second"); err != nil || c.Client != "Iv23li-ours" {
		t.Errorf("the second connection = %+v, %v, want the site's App kept", c, err)
	}
}
