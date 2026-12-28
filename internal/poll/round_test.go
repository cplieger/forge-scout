package poll_test

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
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

// turn is one whole round of c, judged at minute.
func turn(t *testing.T, c *poll.Connection, minute int) (changed bool, all []keep.Waits) {
	t.Helper()
	var told poll.Told
	for _, err := range []error{c.Repositories(t.Context(), &told), c.Items(t.Context(), &told), c.Runs(t.Context(), at(minute), &told)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	site := poll.Site{Store: c.Store, ID: c.Site, Persons: []string{"Me", "work"}}
	_, changed, err := site.Judge(t.Context(), at(minute))
	if err != nil {
		t.Fatal(err)
	}
	if all, err = c.Store.Waits(t.Context(), c.Site); err != nil {
		t.Fatal(err)
	}
	return changed, all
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
	other := &poll.Connection{Reader: r, Store: c.Store, Owners: []string{"firm"}, Site: c.Site}
	if other.ID, err = c.Store.Connection(t.Context(), c.Site); err != nil {
		t.Fatal(err)
	}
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
	if _, open := round(t, c); !slices.Equal(open, []int{1, 2, 3}) {
		t.Fatalf("the first round holds %v, want all three", open)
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
		if told, open := look(); told.Wrote != wrote || told.Left != 0 || told.Asked != 1 || !slices.Equal(open, []int{1, 2, 3}) {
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
	told, open := look()
	if !slices.Equal(open, []int{2, 3, 4}) || told.Left != 1 || told.Asked != 1 || len(told.Cut) != 0 {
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
	if told, open = round(t, c); told.Wrote != 0 || told.Left != 0 || !slices.Equal(open, []int{2, 3, 4}) {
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
	gitLab := func(title, checks string, updated time.Time) {
		t.Helper()
		f := gitlabtest.New(t)
		f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
		f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
		f.AddProject(&gitlabtest.Project{Path: "team/lib", Name: "lib", ID: 21, DefaultBranch: "main", Visibility: "public"})
		f.MergeRequests.Add(21, &gitlabtest.MergeRequest{
			IID: 1, Title: title, Author: "me", SourceBranch: "x", TargetBranch: "main", HeadSHA: "a1", State: "opened", PipelineStatus: checks, CreatedAt: began, UpdatedAt: updated,
		})
		r, err := sites.NewReader(t.Context(), f.Client(t, "glpat-test"))
		if err != nil {
			t.Fatal(err)
		}
		c.Reader = r
	}
	for _, step := range []struct {
		title, checks string
		minute, asked int
		look, again   bool
		want          forge.Verdict
	}{
		{title: "one", checks: "RUNNING", asked: 1, want: forge.VerdictPending},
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
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test", forgeapi.WithAttemptHook(g.Hook())))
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
	const all = 1003
	fill := func(f *githubtest.Fake, closed int) {
		for n := 1; n <= all; n++ {
			state := "open"
			if n == closed {
				state = "closed"
			}
			issue(f, "me/app", n, state, "one")
		}
	}
	f, c := home(t)
	fill(f, 0)
	if told, open := round(t, c); len(open) != all || len(told.Cut) != 0 {
		t.Fatalf("the first round holds %d items after %v, want all %d", len(open), told.Cut, all)
	}
	reads, err := c.Store.Reads(t.Context(), c.ID)
	if err != nil || reads[keep.Changes].Since.IsZero() {
		t.Errorf("Reads = %v, %v, want a time to ask for changes from", reads, err)
	}
	f, c.Reader = gitHub(t, "app")
	fill(f, 2)
	if told, open := round(t, c); len(open) != all-1 || told.Left != 1 || told.Asked != 1 {
		t.Errorf("after one was closed: %d items, %+v, want it gone", len(open), told)
	}
}
