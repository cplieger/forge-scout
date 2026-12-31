package keep_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

var began = time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)

func at(minute int) time.Time { return began.Add(time.Duration(minute) * time.Minute) }

func open(t *testing.T) *keep.Store {
	t.Helper()
	return keep.New(storetest.DB(t, keep.Parts()...))
}

// store is a new store with a site and two connections to it.
func store(t *testing.T) (s *keep.Store, site, first, second int64) {
	t.Helper()
	s = open(t)
	for key, id := range map[string]*int64{"first": &first, "second": &second} {
		c := &keep.Connection{Key: key, Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
		if err := s.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatalf("SaveConnection = %v", err)
		}
		*id, site = c.ID, c.Site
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
	var ended []keep.Ended
	for _, k := range leave {
		ended = append(ended, keep.Ended{Address: k, Asked: at(0)})
	}
	if err := s.SaveItems(t.Context(), site, connection, write, ended); err != nil {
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

func TestWhatOneAccountCannotSeeStaysAsTheOtherTold(t *testing.T) {
	s, site, first, second := store(t)
	a, b := full(1), full(1)
	b.Asked = at(2)
	b.Item.Checks, b.Item.Mergeable, b.Item.LastWord, b.Item.Head = forge.VerdictUnknown, forge.NotKnown, nil, ""
	save(t, s, site, first, []forge.Held{a})
	save(t, s, site, second, []forge.Held{b})
	k := a.Item.Address()
	if it := known(t, s, first)[k].Item; it.Checks != a.Item.Checks || it.Mergeable != forge.Yes || it.Head != "a1" || it.LastWord == nil || it.LastWord.By != "her" {
		t.Errorf("after an answer that tells less: %+v with word %+v, want what the first one told", it, it.LastWord)
	}
	b.Asked, b.Item.Head = at(3), "b2"
	save(t, s, site, second, []forge.Held{b})
	if it := known(t, s, first)[k].Item; it.Checks != forge.VerdictUnknown || it.Mergeable != forge.NotKnown || it.Head != "b2" {
		t.Errorf("after a new commit: %+v, want nothing of the old one's checks", it)
	}
}

func TestAnItemThatEndedStaysGone(t *testing.T) {
	s, site, first, _ := store(t)
	var kinds []string
	told := make(chan struct{}, 8)
	stop := s.DB().OnSaved(func(all []sqlitestore.Change) {
		for i := range all {
			kinds = append(kinds, all[i].Kind)
		}
		told <- struct{}{}
	})
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	if err := s.SaveItems(t.Context(), site, first, nil, []keep.Ended{{Address: h.Item.Address(), Asked: at(5)}}); err != nil {
		t.Fatal(err)
	}
	stop()
	if !slices.Contains(kinds, keep.ChangedWaiting) {
		t.Errorf("an item that leaves tells of %v, want what waits among them", kinds)
	}
	for minute, there := range map[int]int{4: 0, 6: 1} {
		h.Asked = at(minute)
		save(t, s, site, first, []forge.Held{h})
		if n := len(known(t, s, first)); n != there {
			t.Errorf("a list asked for at minute %d, after it ended at 5: %d items, want %d", minute, n, there)
		}
		save(t, s, site, first, nil, h.Item.Address())
	}
}

// TestAClosedItemIsGoneForEverybody has two connections hold one item, which one of
// them hears is closed, or no longer keeps.
func TestAClosedItemIsGoneForEverybody(t *testing.T) {
	s, site, first, second := store(t)
	h := full(1)
	for _, step := range []struct {
		closed bool
		left   int
	}{{false, 1}, {true, 0}} {
		save(t, s, site, first, []forge.Held{h})
		save(t, s, site, second, []forge.Held{h})
		if err := s.SaveItems(t.Context(), site, first, nil, []keep.Ended{{Address: h.Item.Address(), Asked: h.Asked, Closed: step.closed}}); err != nil {
			t.Fatal(err)
		}
		if n := len(known(t, s, second)); n != step.left || rows(t, s, "items") != step.left {
			t.Errorf("closed %v: the other connection holds %d of %d items, want %d", step.closed, n, rows(t, s, "items"), step.left)
		}
	}
}

// TestALateCloseTakesNothingAway has one connection hear late that an item was
// closed, which another one has seen open again since.
func TestALateCloseTakesNothingAway(t *testing.T) {
	s, site, first, second := store(t)
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	h.Asked = at(5)
	save(t, s, site, second, []forge.Held{h})
	for _, step := range []struct{ minute, left int }{{4, 1}, {6, 0}} {
		if err := s.SaveItems(t.Context(), site, first, nil, []keep.Ended{{Address: h.Item.Address(), Asked: at(step.minute), Closed: true}}); err != nil {
			t.Fatal(err)
		}
		if n := rows(t, s, "items"); n != step.left {
			t.Errorf("a close of minute %d leaves %d items, want %d", step.minute, n, step.left)
		}
	}
}

// waiting is what waits.
func waiting(t *testing.T, s *keep.Store) (all []keep.Waits) {
	t.Helper()
	needs, err := s.Needs(t.Context(), keep.Everyone)
	if err != nil {
		t.Fatal(err)
	}
	for i := range needs {
		all = append(all, needs[i].Waits)
	}
	return all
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

func TestTheTablesAndQueries(t *testing.T) {
	storetest.Rules(t, keep.Part)
	db := storetest.DB(t, keep.Parts()...)
	storetest.Queries(t, db, ".")
	storetest.Schema(t, db, "testdata/schema.sql")
	storetest.NoScan(t, db, "items", "select id from items where site = ? and repo_ref = ? and kind = ? and number = ?")
	storetest.NoScan(t, db, "items", "select i.id from kept k join items i on i.id = k.item where k.connection = ?")
}
