package poll_test

import (
	"context"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
	"github.com/cplieger/go/sqlitestore"
)

// nameOwners has the connection of c name owners.
func nameOwners(t *testing.T, c *poll.Connection, owners ...string) {
	t.Helper()
	to, err := c.Store.ConnectionAt(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	to.Owners, c.Owners = owners, owners
	if _, err := c.Store.ChangeConnection(t.Context(), &to); err != nil {
		t.Fatal(err)
	}
}

// TestAnOldFindingOfAnOwnerNamedAgain names an owner, takes it off and names it again.
func TestAnOldFindingOfAnOwnerNamedAgain(t *testing.T) {
	_, c, s, round := ledger(t)
	s.lists[11] = sites.List[forge.Finding]{Rows: []forge.Finding{severe(11, "1", began.Add(-90*24*time.Hour))}}
	nameOwners(t, c, "me")
	for step, owners := range [][]string{{"me"}, nil, {"me"}} {
		if step > 0 {
			nameOwners(t, c, owners...)
		}
		all := round()
		w, there := all["code 1"]
		if there != (owners != nil) || !w.Up.IsZero() {
			t.Errorf("step %d: the finding waits %v since %v, want it while its owner is named, and never as news", step, there, w.Up)
		}
	}
}

// TestAnOldPullRequestOfAnOwnerNamedAgain does it at a site that is read by repository.
func TestAnOldPullRequestOfAnOwnerNamedAgain(t *testing.T) {
	_, c := home(t)
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/lib", Name: "lib", ID: 21, DefaultBranch: "main", Visibility: "public"})
	f.MergeRequests.Add(21, &gitlabtest.MergeRequest{IID: 1, Title: "t", Author: "her", SourceBranch: "x", TargetBranch: "main", HeadSHA: "a1", State: "opened", CreatedAt: began, UpdatedAt: began})
	r, err := sites.NewReader(t.Context(), f.Client(t, "glpat-test"))
	if err != nil {
		t.Fatal(err)
	}
	c.Reader = r
	nameOwners(t, c, "team")
	for step, owners := range [][]string{{"team"}, nil, {"team"}} {
		if step > 0 {
			nameOwners(t, c, owners...)
		}
		_, open := round(t, c)
		if n := news(t, c); len(n) > 0 || (len(open) > 0) != (owners != nil) {
			t.Errorf("step %d: open is %v and new %v, want the old pull request while its owner is named, and never as news", step, open, n)
		}
	}
}

// TestWhatARuleHidIsNoNews leaves a repository out, and then its findings alone, after an
// issue, a failure and a finding came up there, and takes each rule back.
func TestWhatARuleHidIsNoNews(t *testing.T) {
	f, c := home(t)
	c.Findings = findings.Source{}
	now := time.Now()
	minute := 0
	round := func(what string, want int, news bool) {
		t.Helper()
		minute++
		var told poll.Told
		for _, err := range []error{c.Repositories(t.Context(), &told), c.Items(t.Context(), &told), c.ReadFindings(t.Context(), &told), c.Runs(t.Context(), now, false, &told)} {
			if err != nil {
				t.Fatal(err)
			}
		}
		site := poll.Site{Store: c.Store, ID: c.Site, Accounts: []poll.Account{{Login: "Me", Shared: true}}}
		if _, _, err := site.Judge(t.Context(), now.Add(time.Duration(minute)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		all := waiting(t, c.Store)
		if len(all) != want {
			t.Fatalf("%s %d wait, want %d: %+v", what, len(all), want, all)
		}
		for i := range all {
			if all[i].Up.IsZero() == news {
				t.Errorf("%s %s came up at %v, want it to be news: %v", what, all[i].Reason, all[i].Up, news)
			}
		}
	}
	round("at first", 0, false)
	// A site tells times in whole seconds, so the first reading was a while ago.
	if err := c.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `update reads set first_whole_at = first_whole_at - 5000`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	created := time.Now()
	f.Issues.Add("me/app", &githubtest.Issue{Number: 2, ID: 2, Title: "hers", Author: "her", AuthorType: "User", State: "open", CreatedAt: created, UpdatedAt: created})
	workflowRun(f, 1, created, "completed", "failure")
	f.Security.Add("me/app", githubtest.AlertCode, map[string]any{
		"number": 1, "state": "open", "created_at": created.Format(time.RFC3339), "html_url": "https://github.com/me/app/security/1", "tool": map[string]any{"name": "CodeQL"},
		"rule": map[string]any{"id": "go/path", "severity": "error", "security_severity_level": "critical"},
	})
	round("when they come up", 3, true)
	c.Unread = func(*forge.Repo) bool { return true }
	round("with the repository left out", 0, false)
	c.Unread = nil
	round("without that rule", 3, false)
	c.NoFindings = func(_ *forge.Repo, kind forge.FindingKind) bool { return kind == forge.FindingCode }
	round("with its findings left out", 2, false)
	c.NoFindings = nil
	round("without a rule", 3, false)

	c.NoFindings = func(*forge.Repo, forge.FindingKind) bool { return true }
	round("with its findings left out again", 2, false)
	c.NoFindings = nil
	f.Security.Add("me/app", githubtest.AlertCode, map[string]any{
		"number": 2, "state": "open", "created_at": time.Now().Add(2 * time.Second).Format(time.RFC3339), "html_url": "https://github.com/me/app/security/2", "tool": map[string]any{"name": "CodeQL"},
		"rule": map[string]any{"id": "go/other", "severity": "error", "security_severity_level": "critical"},
	})
	var told poll.Told
	if err := c.ReadFindings(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (&poll.Site{Store: c.Store, ID: c.Site}).Judge(t.Context(), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, w := range waiting(t, c.Store) {
		if w.Finding != "" && w.Up.IsZero() == (w.Finding == "code 2") {
			t.Errorf("%s came up at %v, want the one from after the rule alone to be news", w.Finding, w.Up)
		}
	}
}

// TestDaysWithoutAReadingAreMadeUpFor has nothing read for 20 days.
func TestDaysWithoutAReadingAreMadeUpFor(t *testing.T) {
	f, c := home(t)
	now := time.Now()
	ago := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	workflowRun(f, 1, ago(21), "completed", "success")
	var told poll.Told
	if err := c.Repositories(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	if err := c.Runs(t.Context(), ago(20), true, &told); err != nil {
		t.Fatal(err)
	}
	workflowRun(f, 2, ago(15), "completed", "failure")
	workflowRun(f, 3, ago(2), "completed", "success")
	if err := c.Runs(t.Context(), now, true, &told); err != nil {
		t.Fatal(err)
	}
	if runs, err := c.Store.Runs(t.Context()); err != nil || len(runs) != 3 {
		t.Errorf("the runs = %+v, %v, want all three", runs, err)
	}
}

// TestMoreRunsThanAListHolds has nothing read for 60 days in which 5,600 runs came.
func TestMoreRunsThanAListHolds(t *testing.T) {
	f, c := home(t)
	now := time.Now().UTC()
	var told poll.Told
	if err := c.Repositories(t.Context(), &told); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SaveRunWalk(t.Context(), c.Site, c.ID, 11, now.AddDate(0, 0, -60)); err != nil {
		t.Fatal(err)
	}
	const all = 5600
	f.Actions.SetRunWindow(1000)
	for i := range all { // the site answers the newest first
		workflowRun(f, int64(all-i), now.Add(-time.Duration(i)*(60*24*time.Hour/all)), "completed", "success")
	}
	for i, day := range []int{0, 1, 7} {
		before := len(f.Requests())
		var told poll.Told
		if err := c.Runs(t.Context(), now.AddDate(0, 0, day), true, &told); err != nil {
			t.Fatal(err)
		}
		if asked := len(f.Requests()) - before; (len(told.Cut) > 0) != (i == 0) || i > 0 && asked > 12 {
			t.Errorf("on day %d the runs take %d requests and are cut by %v, want them whole after the first time", day, asked, told.Cut)
		}
	}
}

// TestWhatIsOpenedAgainIsNews has an issue from long before a person named a branch be opened
// again after everything was read once more.
func TestWhatIsOpenedAgainIsNews(t *testing.T) {
	f, c := home(t)
	round(t, c)
	if err := c.Store.Choose(t.Context(), nil, func(string) []string { return []string{"next"} }, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.Branches = func(string) []string { return []string{"next"} }
	round(t, c)
	old := time.Now().AddDate(0, -1, 0)
	f.Issues.Add("me/app", &githubtest.Issue{Number: 9, ID: 9, Title: "again", Author: "her", AuthorType: "User", State: "open", CreatedAt: old, UpdatedAt: time.Now()})
	round(t, c)
	site := poll.Site{Store: c.Store, ID: c.Site, Accounts: []poll.Account{{Login: "Me", Shared: true}}}
	if _, _, err := site.Judge(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if all := waiting(t, c.Store); len(all) != 1 || all[0].Up.IsZero() {
		t.Errorf("%+v waits, want the issue as news", all)
	}
}
