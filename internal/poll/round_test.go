package poll_test

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/sqlitestore"
)

// gitHub is a simulated GitHub where "me" owns repository 11, called app, and
// an archived one, and a reader of it.
func gitHub(t *testing.T, app string) (*githubtest.Fake, *sites.Reader) {
	t.Helper()
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	me := forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}
	f.AddRepo(&githubtest.Repo{Name: app, ID: 11, Owner: me, DefaultBranch: "main", HasIssues: true, Push: true})
	f.AddRepo(&githubtest.Repo{Name: "old", ID: 12, Owner: me, DefaultBranch: "main", HasIssues: true, Push: true, Archived: true})
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test"))
	if err != nil {
		t.Fatal(err)
	}
	return f, r
}

// home is a connection to such a site with an empty store.
func home(t *testing.T) (*githubtest.Fake, *poll.Connection) {
	t.Helper()
	f, r := gitHub(t, "app")
	s, err := keep.Open(t.Context(), t.TempDir(), "4.0.0", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(t.Context()) })
	c := &poll.Connection{Reader: r, Store: s, Owners: []string{"me"}}
	if c.Site, err = s.Site(t.Context(), "github", "https://github.com"); err != nil {
		t.Fatal(err)
	}
	if c.ID, err = s.Connection(t.Context(), c.Site); err != nil {
		t.Fatal(err)
	}
	return f, c
}

func issue(f *githubtest.Fake, repo string, n int, state, title string) {
	f.Issues.Add(repo, &githubtest.Issue{Number: n, ID: int64(n), Title: title, Author: "her", AuthorType: "User", State: state, CreatedAt: began, UpdatedAt: began})
}

func round(t *testing.T, c *poll.Connection) (told poll.Told, open []int) {
	t.Helper()
	if err := c.Repositories(t.Context(), &told); err != nil {
		t.Fatalf("Repositories = %v", err)
	}
	if err := c.Items(t.Context(), &told); err != nil {
		t.Fatalf("Items = %v", err)
	}
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for k := range known {
		open = append(open, k.Number)
	}
	slices.Sort(open)
	return told, open
}

func TestRounds(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "one")
	issue(f, "me/app", 2, "open", "two")
	issue(f, "me/old", 3, "open", "of an archived one")

	told, open := round(t, c)
	if !slices.Equal(open, []int{1, 2}) || told.Wrote != 2 || len(told.Cut) != 0 {
		t.Fatalf("the first round holds %v after %+v, want issues 1 and 2", open, told)
	}
	if told, _ = round(t, c); told.Wrote != 0 || told.Asked != 0 || told.Left != 0 {
		t.Errorf("a round without news = %+v, want nothing written or asked", told)
	}

	// The same site a day later.
	f, c.Reader = gitHub(t, "app")
	issue(f, "me/app", 1, "closed", "one")
	issue(f, "me/app", 2, "open", "new")
	if told, open = round(t, c); !slices.Equal(open, []int{2}) || told.Wrote != 1 || told.Asked != 1 || told.Left != 1 {
		t.Errorf("after one was closed and one renamed: %v and %+v, want issue 2 alone", open, told)
	}

	reads, err := c.Store.Reads(t.Context(), c.ID)
	if err != nil || reads["issue owner me"].FirstWhole.IsZero() || reads["issue owner me"].Cut != "" {
		t.Errorf("Reads = %+v, %v, want the owner's issues read whole", reads, err)
	}
}

func TestARoundThatFailsTakesNothingAway(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "one")
	if _, open := round(t, c); !slices.Equal(open, []int{1}) {
		t.Fatalf("the first round holds %v", open)
	}
	f.Answer("POST /graphql", http.StatusBadGateway, nil, "")
	told, open := round(t, c)
	if !slices.Equal(open, []int{1}) || told.Asked != 0 || len(told.Cut) == 0 {
		t.Errorf("after a failing round: %v and %+v, want issue 1 kept and the lists named as cut", open, told)
	}
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for k, h := range known {
		if !h.Lost.IsZero() || k.Kind != forge.KindIssue {
			t.Errorf("%v is held as %+v, want it not lost", k, h)
		}
	}
}

func TestARenamedRepositoryKeepsItsItems(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "one")
	round(t, c)
	id := func() (n int64) {
		t.Helper()
		if err := c.Store.DB().Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			return tx.QueryRowContext(ctx, "select id from items").Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := id()
	// The same site a day later, when its owner has renamed app to tool.
	later, r := gitHub(t, "tool")
	issue(later, "me/tool", 1, "open", "one")
	c.Reader = r
	told, open := round(t, c)
	if !slices.Equal(open, []int{1}) || id() != before || told.Left != 0 || told.Asked != 0 {
		t.Errorf("after the new name: %v and %+v, id %d, want the same item %d", open, told, id(), before)
	}
	known, _ := c.Store.Known(t.Context(), c.ID)
	for _, h := range known {
		if h.Item.Repo != "me/tool" {
			t.Errorf("the item stands in %s, want me/tool", h.Item.Repo)
		}
	}
}

func TestJudgeSaysWhatWaits(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "hers")
	workflowRun(f, 1, began, "completed", "failure")
	judge := func(minute int, first bool) (told poll.Told, all []keep.Waits) {
		t.Helper()
		for _, step := range []error{c.Repositories(t.Context(), &told), c.Items(t.Context(), &told), c.Runs(t.Context(), at(minute), &told), c.Judge(t.Context(), at(minute), first, &told)} {
			if step != nil {
				t.Fatal(step)
			}
		}
		all, err := c.Store.Waits(t.Context(), c.Site)
		if err != nil {
			t.Fatal(err)
		}
		return told, all
	}
	told, all := judge(1, true)
	if told.Waits != 2 || !told.WaitsChanged || len(all) != 2 || all[0].Reason != needs.WorkflowFailing || all[1].Reason != needs.FromSomeoneElse || !all[0].Up.IsZero() {
		t.Fatalf("the first round: %+v and %+v, want a failing workflow, then her issue, neither of them new", told, all)
	}
	if told, _ = judge(2, false); told.WaitsChanged {
		t.Errorf("a round without news: %+v, want no change", told)
	}
	issue(f, "me/app", 2, "open", "hers too")
	if _, all = judge(3, false); len(all) != 3 || !all[2].Up.Equal(at(3)) || all[2].Item.Number != 2 {
		t.Errorf("after a new issue: %+v, want it to have come up now", all)
	}
}
