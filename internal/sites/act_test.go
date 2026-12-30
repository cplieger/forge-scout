package sites_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

// TestARunThatIsGoneStopsNoOther starts three failed runs again, of which GitHub no
// longer has the first, or answers nothing any more.
func TestARunThatIsGoneStopsNoOther(t *testing.T) {
	const head = "a1b2c3d"
	for name, tc := range map[string]struct {
		status int
		sent   int
		partly bool
	}{
		"gone":         {status: http.StatusNotFound, sent: 3, partly: true},
		"runs already": {status: http.StatusForbidden, sent: 3, partly: true},
		"away":         {status: http.StatusBadGateway, sent: 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := githubtest.New(t, forgeapi.ProductGitHubCom)
			f.SetUser(&githubtest.User{Login: "me", ID: 1})
			f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", Push: true})
			now := time.Now()
			f.Pulls.Add("me/app", &githubtest.PullRequest{Number: 2, Title: "t", Author: "her", AuthorType: "User", State: "OPEN", HeadRef: "f", HeadSHA: head, BaseRef: "main", CreatedAt: now, UpdatedAt: now})
			for id := range int64(3) {
				f.Actions.AddRun(&githubtest.WorkflowRun{Repo: "me/app", RepoID: 11, ID: id + 7, RunNumber: id + 7, WorkflowID: 5, Path: "ci.yaml", HeadBranch: "f", HeadSHA: head, Event: "push", Status: "completed", Conclusion: "failure", CreatedAt: now, UpdatedAt: now})
			}
			f.Answer("POST /repos/me/app/actions/runs/7/rerun-failed-jobs", tc.status, nil, `{"message":"no"}`)
			r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test", forgeapi.WithMutations(true)))
			if err != nil {
				t.Fatal(err)
			}
			repos := r.Repositories(t.Context(), []string{"me"})
			if len(repos) != 1 || len(repos[0].Rows) != 1 {
				t.Fatalf("Setup: %+v", repos)
			}
			err = r.RerunChecks(t.Context(), &repos[0].Rows[0], 2, head, []int64{7, 8, 9})
			if err == nil || errors.Is(err, sites.ErrPartly) != tc.partly {
				t.Errorf("RerunChecks = %v, want a part done: %v", err, tc.partly)
			}
			var sent []string
			for _, q := range f.Requests() {
				if strings.HasSuffix(q.Route, "/rerun-failed-jobs") {
					sent = append(sent, q.Route)
				}
			}
			if len(slices.Compact(sent)) != tc.sent {
				t.Errorf("%q was sent, want %d of them", sent, tc.sent)
			}
		})
	}
}
