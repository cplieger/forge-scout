package keep_test

import (
	"context"
	"errors"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// TestARemovedConnectionLeavesNothingBehind removes one of two connections at a
// site, then the other: what both keep stays with the first removal.
func TestARemovedConnectionLeavesNothingBehind(t *testing.T) {
	s, site, first, second := store(t)
	both, alone := full(1), full(2)
	save(t, s, site, first, []forge.Held{both, alone})
	save(t, s, site, second, []forge.Held{both})
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}
	for _, connection := range []int64{first, second} {
		if err := s.SaveRepositories(t.Context(), site, connection, "me", at(1), []forge.Repo{repo}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Judge(t.Context(), site, at(2), func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: "ci.yaml", Branch: "main", Run: 7, Mark: "7"}}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveConnection(t.Context(), "first", 7); !errors.Is(err, keep.ErrChangedConnection) {
		t.Errorf("the removal under another credential = %v", err)
	}
	for _, step := range []struct {
		key                   string
		items, repos, waiting int
	}{{"nobody", 2, 1, 1}, {"first", 1, 1, 1}, {"second", 0, 0, 0}, {"second", 0, 0, 0}} {
		if _, err := s.RemoveConnection(t.Context(), step.key, 0); err != nil {
			t.Fatalf("RemoveConnection(%s) = %v", step.key, err)
		}
		if i, r, w := rows(t, s, "items"), rows(t, s, "repositories"), rows(t, s, "waiting"); i != step.items || r != step.repos || w != step.waiting {
			t.Errorf("after %s: %d items, %d repositories and %d reasons, want %+v", step.key, i, r, w, step)
		}
	}
	if n := rows(t, s, "sites"); n != 1 {
		t.Errorf("%d sites, want the one the mutes hang on", n)
	}
}

// TestASiteThatMovesIsReadAgain gives a site another address: a mute stays, and
// nothing that was read at the old one.
func TestASiteThatMovesIsReadAgain(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	if err := s.SaveRead(t.Context(), first, "any list", at(1), true, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Judge(t.Context(), site, at(2), func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{{Reason: needs.Idle, Item: h.Item.Address(), RepoID: 11, Mark: "a"}}
	}); err != nil {
		t.Fatal(err)
	}
	waits := waiting(t, s)
	if len(waits) != 1 {
		t.Fatalf("%+v waits, want one", waits)
	}
	if done, err := s.Mute(t.Context(), keep.Everyone, waits[0].ID, "a", "me", at(3)); err != nil || !done {
		t.Fatalf("Mute = %v, %v", done, err)
	}
	if err := s.SaveConnection(t.Context(), &keep.Connection{Key: "first", Kind: "github", Web: "https://moved.example"}, 0); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"items": 0, "repositories": 0, "waiting": 0, "reads": 0, "kept": 0, "mutes": 1, "connections": 2, "sites": 1} {
		if n := rows(t, s, table); n != want {
			t.Errorf("%d rows in %s after the move, want %d", n, table, want)
		}
	}
}

func TestWhatWouldMixTwoConnections(t *testing.T) {
	s := open(t)
	put := func(key, kind, web string, account, binding, expected int64) error {
		return s.SaveConnection(t.Context(), &keep.Connection{Key: key, Kind: kind, Web: web, AccountID: account, Binding: binding, Token: "sealed", Owners: []string{"me"}}, expected)
	}
	const old, other, moved = "https://git.example", "https://other.example", "https://new.example"
	for i, step := range []struct {
		key, kind, web             string
		account, binding, expected int64
		want                       error
	}{
		{"mine", "gitea", old, 1, 5, 0, nil},
		{"hers", "gitea", old, 2, 6, 0, nil},
		{"third", "gitea", other, 1, 7, 0, nil},
		{"mine", "gitea", old, 1, 8, 4, keep.ErrChangedConnection},
		{"new", "gitea", old, 1, 8, 4, keep.ErrChangedConnection},
		{"mine", "gitea", old, 2, 8, 5, keep.ErrOtherAccount},
		{"mine", "gitea", other, 1, 8, 5, keep.ErrOtherSite},
		{"mine", "gitlab", moved, 1, 8, 5, keep.ErrOtherSite},
		{"new", "gitlab", old, 1, 8, 0, keep.ErrOtherSite},
		{"mine", "gitea", moved, 1, 8, 5, nil},
	} {
		if err := put(step.key, step.kind, step.web, step.account, step.binding, step.expected); !errors.Is(err, step.want) {
			t.Errorf("step %d = %v, want %v", i, err, step.want)
		}
	}
	mine, err := s.ConnectionAt(t.Context(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	hers, err := s.ConnectionAt(t.Context(), "hers")
	if err != nil {
		t.Fatal(err)
	}
	if mine.Web != moved || hers.Web != moved || mine.Site != hers.Site {
		t.Errorf("after the site moved: mine %+v, hers %+v, want one site at its new address", mine, hers)
	}
}

// TestTheAddressOfARemovedConnectionIsFree moves a connection to it, and connects
// another kind of site there.
func TestTheAddressOfARemovedConnectionIsFree(t *testing.T) {
	const old, next = "https://old.example", "https://new.example"
	for name, tc := range map[string]struct {
		before []keep.Connection
		remove string
		then   keep.Connection
	}{
		"moved there": {
			before: []keep.Connection{{Key: "main", Kind: "gitea", Web: old}, {Key: "try", Kind: "gitea", Web: next}},
			remove: "try", then: keep.Connection{Key: "main", Kind: "gitea", Web: next},
		},
		"another kind there": {
			before: []keep.Connection{{Key: "main", Kind: "gitea", Web: old}},
			remove: "main", then: keep.Connection{Key: "other", Kind: "gitlab", Web: old},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			for i := range tc.before {
				if err := s.SaveConnection(t.Context(), &tc.before[i], 0); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.RemoveConnection(t.Context(), tc.remove, 0); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveConnection(t.Context(), &tc.then, 0); err != nil {
				t.Fatalf("SaveConnection = %v", err)
			}
			if c, err := s.ConnectionAt(t.Context(), tc.then.Key); err != nil || c.Web != tc.then.Web || c.Kind != tc.then.Kind {
				t.Errorf("the connection = %+v, %v, want it at %s", c, err, tc.then.Web)
			}
		})
	}
}

// TestWhereARestoreTakesATokenOver holds connections of a backup against today's.
func TestWhereARestoreTakesATokenOver(t *testing.T) {
	today := keep.Connection{Key: "home", Kind: "gitea", Web: "https://git.example", API: "https://api.git.example", Account: "me", AccountID: 7, Token: "sealed", Binding: 5, Home: true, Person: ann, Owners: []string{"me"}}
	for name, tc := range map[string]struct {
		change func(c *keep.Connection)
		token  string
	}{
		"the same":         {func(*keep.Connection) {}, "sealed"},
		"another name":     {func(c *keep.Connection) { c.Name = "x" }, "sealed"},
		"another key":      {func(c *keep.Connection) { c.Key = "work" }, ""},
		"another address":  {func(c *keep.Connection) { c.Web = "https://git.elsewhere.example" }, ""},
		"another program":  {func(c *keep.Connection) { c.Kind = "gitlab" }, ""},
		"another API":      {func(c *keep.Connection) { c.API = "" }, ""},
		"not at home then": {func(c *keep.Connection) { c.Home = false }, ""},
		"another account":  {func(c *keep.Connection) { c.AccountID = 8 }, ""},
		"everybody's then": {func(c *keep.Connection) { c.Person, c.Shared = 0, true }, ""},
		"ben's then":       {func(c *keep.Connection) { c.Person = ben }, ""},
		"an owner less":    {func(c *keep.Connection) { c.Owners = nil }, "sealed"},
		"in capitals":      {func(c *keep.Connection) { c.Owners = []string{"ME"} }, "sealed"},
		"one taken off":    {func(c *keep.Connection) { c.Owners = []string{"me", "own"} }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			now, back := open(t), open(t)
			theirs := today
			tc.change(&theirs)
			theirs.Token, theirs.Binding = "", 3
			for s, c := range map[*keep.Store]*keep.Connection{now: new(today), back: &theirs} {
				if err := s.SaveConnection(t.Context(), c, 0); err != nil {
					t.Fatal(err)
				}
			}
			over(t, now, back, keep.Part.Restored)
			if all, err := back.Connections(t.Context()); err != nil || len(all) != 1 || all[0].Token != tc.token || (all[0].Binding == 5) != (tc.token != "") {
				t.Errorf("the connections = %+v, %v, want the token %q", all, err, tc.token)
			}
		})
	}
}

// TestAWayBackBringsNoTokenBack has a token in the earlier state that was taken away
// since.
func TestAWayBackBringsNoTokenBack(t *testing.T) {
	now, back := open(t), open(t)
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", AccountID: 7, Token: "old"}
	if err := back.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	c = keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", AccountID: 7}
	if err := now.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	over(t, now, back, keep.Part.WentBack)
	if all, err := back.Connections(t.Context()); err != nil || len(all) != 1 || all[0].Token != "" {
		t.Errorf("the connections = %+v, %v, want none with a token", all, err)
	}
}

// over has take carry over from now what no backup holds, into back.
func over(t *testing.T, now, back *keep.Store, take func(ctx context.Context, today, tx *sqlitestore.Tx) error) {
	t.Helper()
	if err := now.DB().Read(t.Context(), func(ctx context.Context, today *sqlitestore.Tx) error {
		return back.DB().Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error { return take(ctx, today, tx) })
	}); err != nil {
		t.Fatal(err)
	}
}
