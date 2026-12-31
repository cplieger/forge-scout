package poll_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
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

// refuse makes the calls of op fail after the first after.
func refuse(op string, after int64) forgeapi.Option {
	var calls atomic.Int64
	return forgeapi.WithAttemptHook(forgeapi.AttemptHook{Before: func(_ context.Context, a forgeapi.Attempt) error {
		if a.Op == op && calls.Add(1) > after {
			return errors.New("refused")
		}
		return nil
	}})
}

// refusing is a reader of f under refuse.
func refusing(t *testing.T, f *githubtest.Fake, op string, after int64) *sites.Reader {
	t.Helper()
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test", refuse(op, after)))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// home is a connection to such a site with an empty store.
func home(t *testing.T) (*githubtest.Fake, *poll.Connection) {
	t.Helper()
	f, r := gitHub(t, "app")
	s := keep.New(storetest.DB(t, keep.Parts()...))
	c := &poll.Connection{Reader: r, Store: s, Owners: []string{"me"}}
	at := &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
	if err := s.SaveConnection(t.Context(), at, 0); err != nil {
		t.Fatal(err)
	}
	c.ID, c.Site = at.ID, at.Site
	return f, c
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

// TestAnOwnerWithoutRepositoriesIsNamed has an owner whose repositories the account does
// not see beside one who has some.
func TestAnOwnerWithoutRepositoriesIsNamed(t *testing.T) {
	f, c := home(t)
	f.Owners.Add(forgeapi.Owner{Login: "bare", ForgeID: 9, Kind: forgeapi.OwnerOrg})
	c.Owners = []string{"me", "bare"}
	if told, _ := round(t, c); !slices.Equal(told.Empty, []string{"bare"}) || len(told.Cut) != 0 {
		t.Errorf("without a repository are %q, cut %v, want bare alone", told.Empty, told.Cut)
	}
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

// turn is one whole round of c, judged at minute.
func turn(t *testing.T, c *poll.Connection, minute int) (changed bool, all []keep.Waits) {
	t.Helper()
	var told poll.Told
	for _, err := range []error{c.Repositories(t.Context(), &told), c.Items(t.Context(), &told), c.Runs(t.Context(), at(minute), false, &told)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	site := poll.Site{Store: c.Store, ID: c.Site, Accounts: []poll.Account{{Login: "Me", Shared: true}, {Login: "work", Shared: true}}}
	_, changed, err := site.Judge(t.Context(), at(minute))
	if err != nil {
		t.Fatal(err)
	}
	return changed, waiting(t, c.Store)
}

func TestJudgeSaysWhatWaits(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "hers")
	workflowRun(f, 1, began, "completed", "failure")
	changed, all := turn(t, c, 1)
	if !changed || len(all) != 2 || all[0].Reason != needs.WorkflowFailing || all[1].Reason != needs.FromSomeoneElse || !all[0].Up.IsZero() || !all[1].Up.IsZero() {
		t.Fatalf("the first round: %v and %+v, want a failing workflow, then her issue, neither of them new", changed, all)
	}
	if changed, _ = turn(t, c, 2); changed {
		t.Error("a round without news changes what waits")
	}
	issue(f, "me/app", 2, "open", "hers too")
	if _, all = turn(t, c, 3); len(all) != 3 || !all[2].Up.Equal(at(3)) || all[2].Item.Number != 2 {
		t.Errorf("after a new issue: %+v, want it to have come up now", all)
	}
}

func TestTwoAccountsAtOneSiteAreJudgedTogether(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "hers")
	workflowRun(f, 1, began, "completed", "failure")
	_, before := turn(t, c, 1)

	// The other account has an organisation of its own and sees nothing of the
	// first one's.
	g := githubtest.New(t, forgeapi.ProductGitHubCom)
	g.SetUser(&githubtest.User{Login: "work", ID: 2})
	g.AddRepo(&githubtest.Repo{Name: "tool", ID: 21, Owner: forgeapi.Owner{Login: "firm", ForgeID: 3, Kind: forgeapi.OwnerOrg}, DefaultBranch: "main", HasIssues: true, Push: true})
	issue(g, "firm/tool", 5, "open", "of a colleague")
	r, err := sites.NewReader(t.Context(), g.Client(t, "ghp_work"))
	if err != nil {
		t.Fatal(err)
	}
	at := &keep.Connection{Key: "work", Kind: "github", Web: "https://github.com", Owners: []string{"firm"}, Shared: true}
	if err := c.Store.SaveConnection(t.Context(), at, 0); err != nil {
		t.Fatal(err)
	}
	other := &poll.Connection{Reader: r, Store: c.Store, Owners: []string{"firm"}, Site: at.Site, ID: at.ID}
	_, all := turn(t, other, 2)
	if len(all) != len(before)+1 {
		t.Fatalf("after the other account's round: %+v, want what waited before and the colleague's issue", all)
	}
	for i := range all {
		if !all[i].Up.IsZero() {
			t.Errorf("%+v is told as new, want what was there before the app looked", all[i])
		}
	}
	if changed, _ := turn(t, c, 3); changed {
		t.Error("the first account's next round changes what waits, want nothing taken from the other one")
	}
}

func TestARepositoryThatMovesBetweenTwoOwnersKeepsItsRuns(t *testing.T) {
	f, c := home(t)
	c.Owners = []string{"me", "firm"}
	site := func(owner forgeapi.Owner) {
		t.Helper()
		f = githubtest.New(t, forgeapi.ProductGitHubCom)
		f.SetUser(&githubtest.User{Login: "me", ID: 1})
		f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: owner, DefaultBranch: "main", HasIssues: true, Push: true})
		f.AddRepo(&githubtest.Repo{Name: "mine", ID: 12, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main"})
		f.AddRepo(&githubtest.Repo{Name: "theirs", ID: 13, Owner: forgeapi.Owner{Login: "firm", ForgeID: 3, Kind: forgeapi.OwnerOrg}, DefaultBranch: "main"})
		r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test"))
		if err != nil {
			t.Fatal(err)
		}
		c.Reader = r
	}
	site(forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser})
	workflowRun(f, 1, began, "completed", "failure")
	if _, all := turn(t, c, 1); len(all) != 1 || all[0].Reason != needs.WorkflowFailing {
		t.Fatalf("before: %+v, want the failure", all)
	}
	site(forgeapi.Owner{Login: "firm", ForgeID: 3, Kind: forgeapi.OwnerOrg})
	var told poll.Told
	if err := c.Repositories(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	runs, err := c.Store.JudgingRuns(t.Context(), c.ID)
	if err != nil || len(runs) != 1 {
		t.Errorf("after it moved to the other owner: %+v, %v, want its run still there", runs, err)
	}
}

func TestAnItemTheSearchLostStaysAndMarksTheList(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "one")
	round(t, c)
	f.Answer("POST /graphql", http.StatusOK, nil, `{"data":{"rateLimit":{"cost":1},"search":{"issueCount":0,"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`)
	var told poll.Told
	if err := c.Items(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil || len(known) != 1 || told.Asked != 1 || told.Cut["issue owner me"] != "overlooked" || len(told.Cut) != 1 {
		t.Errorf("after a search that lost it: %d items, %+v, %v, want it kept and its owner's list marked", len(known), told, err)
	}
	reads, err := c.Store.Reads(t.Context(), c.ID)
	if r := reads["issue owner me"]; err != nil || r.Cut != "overlooked" || !r.Whole.Equal(r.Asked) {
		t.Errorf("Reads = %+v, %v, want the list read whole and marked", r, err)
	}
}

func TestALookReadsOnlyWhatChanged(t *testing.T) {
	f, c := home(t)
	pull := func(n int, state, head, check string, minute int) {
		t.Helper()
		f.Pulls.Add("me/app", &githubtest.PullRequest{
			Number: n, Title: "t", Author: "her", AuthorType: "User", State: state, HeadRef: "f", HeadSHA: head, BaseRef: "main", CreatedAt: began, UpdatedAt: began.Add(time.Duration(minute) * time.Minute),
		})
		f.Commits.AddCheckRun("me/app", head, &githubtest.CheckRun{Name: "ci", Status: map[bool]string{true: "in_progress", false: "completed"}[check == ""], Conclusion: check})
	}
	hers := func(state string, n, minute int) {
		f.Issues.Add("me/app", &githubtest.Issue{Number: n, ID: int64(n), Title: "one", Author: "her", AuthorType: "User", State: state, CreatedAt: began, UpdatedAt: began.Add(time.Duration(minute) * time.Minute)})
	}
	hers("open", 1, 0)
	hers("open", 2, 30)
	pull(3, "OPEN", "a3", "", 0)
	pull(5, "OPEN", "a5", "success", 30)
	if _, open := round(t, c); !slices.Equal(open, []int{1, 2, 3, 5}) {
		t.Fatalf("the first round holds %v, want all four", open)
	}
	look := func() (told poll.Told, open []int) {
		t.Helper()
		if err := c.Changes(t.Context(), &told); err != nil {
			t.Fatal(err)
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
	// Request 3, whose checks run, is asked for, which tells its last word too:
	// a list does not.
	for _, wrote := range []int{1, 0} {
		if told, open := look(); told.Wrote != wrote || told.Left != 0 || told.Asked != 1 || !slices.Equal(open, []int{1, 2, 3, 5}) {
			t.Errorf("a look without news: %+v holding %v, want %d written and 3 asked for", told, open, wrote)
		}
	}

	// An hour later on the same site: 1 was closed, 4 is new, and 3 passed its
	// checks, which GitHub counts as no change.
	f, c.Reader = gitHub(t, "app")
	hers("closed", 1, 60)
	hers("open", 2, 30)
	hers("open", 4, 60)
	pull(3, "OPEN", "a3", "success", 0)
	pull(5, "OPEN", "a5", "success", 30)
	told, open := look()
	if !slices.Equal(open, []int{2, 3, 4, 5}) || told.Left != 1 || told.Asked != 1 || len(told.Cut) != 0 {
		t.Errorf("a look an hour later: %+v holding %v, want 1 gone, 4 new and 3 asked for", told, open)
	}
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for k, h := range known {
		if k.Number == 3 && h.Item.Checks != forge.VerdictPassing {
			t.Errorf("request 3 is held with checks %q, want them passed", h.Item.Checks)
		}
	}
	// What a look did not find, the whole lists have nothing to add to.
	if told, open = round(t, c); told.Wrote != 0 || told.Left != 0 || !slices.Equal(open, []int{2, 3, 4, 5}) {
		t.Errorf("the whole lists after it: %+v holding %v, want nothing new", told, open)
	}
}

func TestAnUpdateDatedIntoTheFutureHidesNoOther(t *testing.T) {
	f, c := home(t)
	at := func(n int, updated time.Time) {
		f.Issues.Add("me/app", &githubtest.Issue{Number: n, ID: int64(n), Title: "one", Author: "her", AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: updated})
	}
	at(1, time.Now().AddDate(1, 0, 0))
	round(t, c)
	at(2, time.Now())
	if err := c.Changes(t.Context(), &poll.Told{}); err != nil {
		t.Fatal(err)
	}
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil || len(known) != 2 {
		t.Errorf("a look holds %d items, %v, want the new one too", len(known), err)
	}
}

// Neither a whole list nor a look at GitLab tells the checks of a request in a
// project of somebody else's.
func TestARequestInSomebodyElsesProjectIsReadByItsNumber(t *testing.T) {
	_, c := home(t)
	c.Owners = nil
	reader := func(f *gitlabtest.Fake, opts ...forgeapi.Option) {
		t.Helper()
		r, err := sites.NewReader(t.Context(), f.Client(t, "glpat-test", opts...))
		if err != nil {
			t.Fatal(err)
		}
		c.Reader = r
	}
	gitLab := func(title, checks string, updated time.Time) *gitlabtest.Fake {
		t.Helper()
		f := gitlabtest.New(t)
		f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
		f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
		f.AddProject(&gitlabtest.Project{Path: "team/lib", Name: "lib", ID: 21, DefaultBranch: "main", Visibility: "public"})
		f.MergeRequests.Add(21, &gitlabtest.MergeRequest{
			IID: 1, Title: title, Author: "me", SourceBranch: "x", TargetBranch: "main", HeadSHA: "a1", State: "opened", PipelineStatus: checks, CreatedAt: began, UpdatedAt: updated,
		})
		reader(f)
		return f
	}
	// The first question about its checks is not answered.
	f := gitLab("one", "RUNNING", began)
	reader(f, refuse("ReadPR", 0))
	if err := c.Items(t.Context(), &poll.Told{}); err != nil {
		t.Fatal(err)
	}
	reader(f)
	for _, step := range []struct {
		title, checks string
		minute, asked int
		look, again   bool
		want          forge.Verdict
	}{
		{title: "one", again: true, asked: 1, want: forge.VerdictPending},
		{title: "one", checks: "SUCCESS", look: true, asked: 1, want: forge.VerdictPassing},
		{title: "one", again: true, want: forge.VerdictPassing},
		{title: "two", checks: "FAILED", look: true, minute: 60, asked: 1, want: forge.VerdictFailing},
	} {
		if !step.again {
			gitLab(step.title, step.checks, began.Add(time.Duration(step.minute)*time.Minute))
		}
		read := c.Items
		if step.look {
			read = c.Changes
		}
		var told poll.Told
		if err := read(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		known, err := c.Store.Known(t.Context(), c.ID)
		if err != nil || len(known) != 1 {
			t.Fatalf("Known = %v, %v, want one request", known, err)
		}
		for _, h := range known {
			if h.Item.Checks != step.want || h.Item.Title != step.title || told.Asked != step.asked {
				t.Errorf("%+v: %q with checks %q after %+v", step, h.Item.Title, h.Item.Checks, told)
			}
		}
	}
}

func TestARoundThatStopsAtTheHalfTakesNothingAway(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "one")
	round(t, c)

	// A day later 1 is no longer listed, and the half of the calls that would
	// say why is used.
	f = githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true})
	issue(f, "me/app", 1, "closed", "one")
	g := &half.Gate{}
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test", forgeapi.WithAttemptHook(g.Hook("home"))))
	if err != nil {
		t.Fatal(err)
	}
	c.Reader = r
	repos, err := c.Store.Repositories(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.Ask(t.Context(), []sites.ItemAsk{{Kind: forge.KindIssue, Repo: repos[slices.IndexFunc(repos, func(r forge.Repo) bool { return !r.Archived })], Number: 1}})
	full := g.Usage()
	for i := range full {
		full[i].Calls = 2500
	}
	g.Restore(full)
	var told poll.Told
	if err := c.Items(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil || len(known) != 1 || told.Asked != 1 || told.Cut["items by their number"] != sites.HalfUsed {
		t.Fatalf("after %+v: %d items, %v, want the one kept and the half named", told, len(known), err)
	}
	for _, h := range known {
		if !h.Lost.IsZero() {
			t.Errorf("the item counts as lost since %v, although nobody asked for it", h.Lost)
		}
	}
}

// GitHub's search answers no more than 1,000 rows.
func TestAnOwnerWithMoreThanTheSearchAnswersIsReadByRepository(t *testing.T) {
	const all = 1001
	fill := func(f *githubtest.Fake, closed int) {
		for n := 1; n <= all; n++ {
			state := "open"
			if n == closed {
				state = "closed"
			}
			f.Issues.Add("me/app", &githubtest.Issue{Number: n, ID: int64(n), Title: "one", Author: "her", AuthorType: "User", State: state, CreatedAt: at(-2 * n), UpdatedAt: at(-2 * n)})
		}
	}
	f, c := home(t)
	fill(f, 0)
	if told, open := round(t, c); len(open) != all || len(told.Cut) != 0 {
		t.Fatalf("the first round holds %d items after %v, want all %d", len(open), told.Cut, all)
	}
	if since(t, c, "issue owner me").IsZero() {
		t.Error("no time is kept to ask for changes from")
	}
	if up := news(t, c); len(up) != 0 {
		t.Errorf("%d reasons of the first round are called new", len(up))
	}
	newer := &githubtest.Issue{Number: all + 1, ID: all + 1, Title: "new", Author: "her", AuthorType: "User", State: "open", CreatedAt: at(9), UpdatedAt: at(9)}
	f.Issues.Add("me/app", newer)
	var told poll.Told
	if err := c.Changes(t.Context(), &told); err != nil || told.Wrote != 1 || len(told.Cut) != 0 {
		t.Fatalf("Changes = %+v, %v, want the new one alone written", told, err)
	}
	if up := news(t, c); !slices.Equal(up, []int{all + 1}) {
		t.Errorf("%v are called new, want the new one", up)
	}
	f, c.Reader = gitHub(t, "app")
	fill(f, 2)
	f.Issues.Add("me/app", newer)
	if told, open := round(t, c); len(open) != all || told.Left != 1 || told.Asked != 1 {
		t.Errorf("after one was closed: %d items, %+v, want it gone", len(open), told)
	}
}

// open are the numbers of the items c holds.
func open(t *testing.T, c *poll.Connection) (numbers []int) {
	t.Helper()
	known, err := c.Store.Known(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for k := range known {
		numbers = append(numbers, k.Number)
	}
	slices.Sort(numbers)
	return numbers
}

func since(t *testing.T, c *poll.Connection, list string) time.Time {
	t.Helper()
	reads, err := c.Store.Reads(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	return reads[list].Since
}

func TestALookGoesOnFromTheNewestChangeLessTheLag(t *testing.T) {
	f, c := home(t)
	hers := func(n int, updated time.Time) {
		f.Issues.Add("me/app", &githubtest.Issue{Number: n, ID: int64(n), Title: "one", Author: "her", AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: updated})
	}
	const list = "issue owner me"
	hers(1, at(0))
	round(t, c)
	if got := since(t, c, list); !got.Equal(at(-5)) {
		t.Fatalf("after the first round it asks from %v, want %v", got, at(-5))
	}
	hers(2, at(60))
	c.Reader = refusing(t, f, "ListMyIssues", 0)
	var told poll.Told
	if err := c.Changes(t.Context(), &told); err != nil || len(told.Cut) == 0 {
		t.Fatalf("Setup: Changes = %+v, %v, want its lists cut", told, err)
	}
	if got := since(t, c, list); !got.Equal(at(-5)) {
		t.Errorf("a list that was cut moves the time on to %v", got)
	}
	c.Reader = refusing(t, f, "none", 0)
	if err := c.Changes(t.Context(), &poll.Told{}); err != nil {
		t.Fatal(err)
	}
	if got := since(t, c, list); !got.Equal(at(55)) || !slices.Equal(open(t, c), []int{1, 2}) {
		t.Errorf("after a whole look it asks from %v and holds %v, want %v and both", got, open(t, c), at(55))
	}
}

func TestItemsOfARepositoryArchivedLaterLeave(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "one")
	round(t, c)
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true, Archived: true})
	if _, held := round(t, c); len(held) != 0 {
		t.Errorf("after it was archived %v are held, want none", held)
	}
}

// An owner that is none of the connection's any more takes everything along
// that was kept for it alone.
func TestAnOwnerTakenOffTakesItsItemsAlong(t *testing.T) {
	f, c := home(t)
	issue(f, "me/app", 1, "open", "hers")
	f.Issues.Add("me/app", &githubtest.Issue{Number: 2, ID: 2, Title: "mine", Author: "me", AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: began})
	workflowRun(f, 1, began, "completed", "failure")
	turn(t, c, 1)
	c.Owners = nil
	_, all := turn(t, c, 2)
	if held := open(t, c); !slices.Equal(held, []int{2}) || slices.ContainsFunc(all, func(w keep.Waits) bool { return w.Reason == needs.WorkflowFailing }) {
		t.Errorf("without the owner %v are held and %+v waits, want the person's own issue alone", held, all)
	}
	if reads, err := c.Store.Reads(t.Context(), c.ID); err != nil || !reads["issue owner me"].Asked.IsZero() || !reads["repositories me"].Asked.IsZero() {
		t.Errorf("Reads = %v, %v, want nothing left of the owner's lists", reads, err)
	}
}

// One owner the site does not know must not keep another's deleted repository.
func TestARepositoryGoesAlthoughAnotherOwnersListFails(t *testing.T) {
	f, c := home(t)
	c.Owners = []string{"me", "nobody"}
	workflowRun(f, 1, began, "completed", "failure")
	if _, all := turn(t, c, 1); len(all) != 1 {
		t.Fatalf("Setup: %+v waits, want the failure", all)
	}
	f = githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "other", ID: 14, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main"})
	c.Reader = refusing(t, f, "none", 0)
	if _, all := turn(t, c, 2); len(all) != 0 {
		t.Errorf("after its repository was deleted %+v waits, want nothing", all)
	}
}

// GitLab's long list names a reviewer who has answered too.
func TestAReviewThatWasGivenIsNotAskedForAtGitLab(t *testing.T) {
	_, c := home(t)
	c.Owners = nil
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/lib", Name: "lib", ID: 21, DefaultBranch: "main", Visibility: "public"})
	for iid, state := range map[int]string{1: "UNREVIEWED", 2: "APPROVED"} {
		f.MergeRequests.Add(21, &gitlabtest.MergeRequest{
			IID: iid, Title: "t", Author: "her", SourceBranch: "x", TargetBranch: "main", HeadSHA: "a1", State: "opened", CreatedAt: began, UpdatedAt: began,
			Reviewers: []gitlabtest.Reviewer{{UserID: 1, State: state}},
		})
	}
	r, err := sites.NewReader(t.Context(), f.Client(t, "glpat-test"))
	if err != nil {
		t.Fatal(err)
	}
	c.Reader = r
	for i := range 2 {
		var told poll.Told
		if err := c.Items(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if held := open(t, c); !slices.Equal(held, []int{1}) || told.Wrote != 1-i || told.Left != 0 {
			t.Errorf("round %d holds %v after %+v, want the one still asked for, written once", i+1, held, told)
		}
	}
}

// news judges the site and answers the items with a reason that came up since
// the app looked.
func news(t *testing.T, c *poll.Connection) (numbers []int) {
	t.Helper()
	site := poll.Site{Store: c.Store, ID: c.Site, Accounts: []poll.Account{{Login: "me", Shared: true}}}
	if _, _, err := site.Judge(t.Context(), at(0)); err != nil {
		t.Fatal(err)
	}
	all := waiting(t, c.Store)
	for i := range all {
		if !all[i].Up.IsZero() {
			numbers = append(numbers, all[i].Item.Number)
		}
	}
	return numbers
}

// Each list is asked for its changes since its own newest one, so that one
// list tells of an item that another one, asked from later on, does not.
func TestALookTakesNoReasonAwayThatItDidNotAskFor(t *testing.T) {
	f, c := home(t)
	theirs := &githubtest.Repo{Name: "theirs", ID: 31, Owner: forgeapi.Owner{Login: "other", ForgeID: 9, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true}
	f.AddRepo(theirs)
	mine := func(repo string, n int, title string, assignees []string, minute int) {
		f.Issues.Add(repo, &githubtest.Issue{Number: n, ID: int64(n), Title: title, Author: "her", AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: at(minute), Assignees: assignees})
	}
	why := func() forge.Why {
		t.Helper()
		known, err := c.Store.Known(t.Context(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for k, h := range known {
			if k.Number == 1 {
				return h.Item.Why
			}
		}
		t.Fatal("issue 1 is not held")
		return forge.Why{}
	}
	mine("me/app", 1, "one", []string{"me"}, 0)
	mine("other/theirs", 2, "two", []string{"me"}, 60)
	round(t, c)
	both := forge.Why{Owner: true, Assigned: true}
	if got := why(); got != both {
		t.Fatalf("Setup: issue 1 is kept for %+v", got)
	}
	look := func() {
		t.Helper()
		if err := c.Changes(t.Context(), &poll.Told{}); err != nil {
			t.Fatal(err)
		}
	}
	if look(); why() != both {
		t.Errorf("a look without news keeps issue 1 for %+v, want both reasons still", why())
	}
	f, c.Reader = gitHub(t, "app")
	f.AddRepo(theirs)
	mine("me/app", 1, "one", nil, 90)
	mine("other/theirs", 2, "two", []string{"me"}, 60)
	if look(); why() != (forge.Why{Owner: true}) {
		t.Errorf("no longer assigned, issue 1 is kept for %+v, want its owner alone", why())
	}
}
