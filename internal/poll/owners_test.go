package poll_test

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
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
