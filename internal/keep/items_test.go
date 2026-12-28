package keep_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

var began = time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)

func at(minute int) time.Time { return began.Add(time.Duration(minute) * time.Minute) }

func open(t *testing.T, data string) *keep.Store {
	t.Helper()
	s, err := keep.Open(t.Context(), data, "4.0.0", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open = %v", err)
	}
	return s
}

// store is a new store with a site and two connections to it.
func store(t *testing.T) (s *keep.Store, site, first, second int64) {
	t.Helper()
	s = open(t, t.TempDir())
	t.Cleanup(func() { _ = s.Close(t.Context()) })
	site, err := s.Site(t.Context(), "github", "https://github.com")
	if err != nil {
		t.Fatalf("Site = %v", err)
	}
	for _, id := range []*int64{&first, &second} {
		if *id, err = s.Connection(t.Context(), site); err != nil {
			t.Fatalf("Connection = %v", err)
		}
	}
	return s, site, first, second
}

func full(n int) forge.Held {
	return forge.Held{Asked: at(1), Lost: at(3), Hidden: true, Item: forge.Item{
		Created: at(-90), Updated: at(-5), LastWord: &forge.Word{By: "her", At: at(-6)}, Target: "main", Checks: forge.VerdictFailing, RepoRef: "v1.a",
		Title: "Ünï", Author: "me", URL: "https://github.com/me/app/pull/1", Repo: "me/app", Owner: "me", Head: "a1", Kind: forge.KindPullRequest,
		Labels: []string{"bug", "ui"}, RepoID: 11, Number: n, Comments: 2, Why: forge.Why{Owner: true, Opened: true, Assigned: true, Review: true},
		Robot: forge.No, Mergeable: forge.Yes, ChangesRequested: forge.No, Queued: forge.Yes, Draft: true,
	}}
}

func known(t *testing.T, s *keep.Store, connection int64) map[forge.Address]*forge.Held {
	t.Helper()
	got, err := s.Known(t.Context(), connection)
	if err != nil {
		t.Fatalf("Known = %v", err)
	}
	return got
}

func save(t *testing.T, s *keep.Store, site, connection int64, write []forge.Held, leave ...forge.Address) {
	t.Helper()
	if err := s.SaveItems(t.Context(), site, connection, write, leave); err != nil {
		t.Fatalf("SaveItems = %v", err)
	}
}

func TestAnItemComesBackAsItWasSaved(t *testing.T) {
	s, site, first, _ := store(t)
	bare := forge.Held{Asked: at(1), Item: forge.Item{RepoRef: "v1.b", Kind: forge.KindIssue, Number: 1, Why: forge.Why{Opened: true}}}
	want := []forge.Held{full(1), bare}
	save(t, s, site, first, want)
	got := known(t, s, first)
	if len(got) != 2 {
		t.Fatalf("Known = %d items, want 2", len(got))
	}
	for _, w := range want {
		if h := got[w.Item.Address()]; !reflect.DeepEqual(*h, w) {
			t.Errorf("Known = %+v\nword %+v\nwant %+v\nword %+v", *h, h.Item.LastWord, w, w.Item.LastWord)
		}
	}
}

func TestTwoConnectionsShareAnItem(t *testing.T) {
	s, site, first, second := store(t)
	a, b := full(1), full(1)
	b.Asked, b.Item.Title, b.Item.Labels, b.Item.Why, b.Item.Owner = at(2), "new", []string{"api"}, forge.Why{Review: true}, ""
	b.Lost, b.Hidden = time.Time{}, false
	save(t, s, site, first, []forge.Held{a})
	save(t, s, site, second, []forge.Held{b})
	k := a.Item.Address()
	if h := known(t, s, first)[k]; h.Item.Title != "new" || h.Item.Why != a.Item.Why || !h.Hidden || h.Item.Owner != "me" {
		t.Errorf("the first knows %+v, want the newer title and its own reasons", h)
	}
	// The first one's answer to an older request arrives late.
	late := full(1)
	late.Item.Title, late.Item.Why = "old", forge.Why{Owner: true}
	save(t, s, site, first, []forge.Held{late})
	if h := known(t, s, first)[k]; h.Item.Title != "new" || h.Item.Why != late.Item.Why || !reflect.DeepEqual(h.Item.Labels, []string{"api"}) {
		t.Errorf("after an older answer the first knows %+v, want the newer facts and the new reasons", h)
	}
	save(t, s, site, first, nil, k)
	if len(known(t, s, first)) != 0 || len(known(t, s, second)) != 1 {
		t.Error("an item that ended for one connection has to stay for the other")
	}
	save(t, s, site, second, nil, k)
	if n := rows(t, s, "items") + rows(t, s, "item_labels"); n != 0 {
		t.Errorf("%d rows are left of an item nobody keeps", n)
	}
}

func rows(t *testing.T, s *keep.Store, table string) (n int) {
	t.Helper()
	if err := s.DB().Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		return tx.QueryRowContext(ctx, "select count(*) from "+table).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWhereTheAppHasNeverStarted(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		fails bool
	}{
		"an empty folder":     {},
		"a lock alone":        {files: []string{"sqlite-live/lock"}},
		"a backup":            {files: []string{"backups/forge-scout-1.db"}, fails: true},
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
			s, err := keep.Open(t.Context(), data, "4.0.0", slog.New(slog.DiscardHandler))
			if (err != nil) != tc.fails {
				t.Fatalf("Open = %v, want an error %v", err, tc.fails)
			}
			if err == nil {
				if err := s.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				again := open(t, data)
				if err := again.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestTheTablesAndQueries(t *testing.T) {
	storetest.Rules(t, keep.Part)
	db := storetest.DB(t, keep.Part)
	storetest.Queries(t, db, ".")
	storetest.Schema(t, db, "testdata/schema.sql")
	storetest.NoScan(t, db, "items", "select id from items where site = ? and repo_ref = ? and kind = ? and number = ?")
	storetest.NoScan(t, db, "items", "select i.id from kept k join items i on i.id = k.item where k.connection = ?")
}
