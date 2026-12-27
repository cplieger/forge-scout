package sites_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

// TestAskTellsWhatBecameOfAnItem asks for items a list did not hold.
func TestAskTellsWhatBecameOfAnItem(t *testing.T) {
	f := gitHub(t)
	f.AddRepo(&githubtest.Repo{Name: "silent", ID: 14, Owner: me, DefaultBranch: "main", HasIssues: true})
	f.AddRepo(&githubtest.Repo{Name: "broken", ID: 15, Owner: me, DefaultBranch: "main", HasIssues: true})
	pull := func(n int, state string, merged time.Time) {
		f.Pulls.Add("me/app", &githubtest.PullRequest{
			Number: n, Title: "t", Author: "other", AuthorType: "User", HeadRef: "x", BaseRef: "main", HeadSHA: "a1", State: state, MergedAt: merged,
			Requested: []string{"me"}, CreatedAt: began, UpdatedAt: began,
		})
	}
	f.Commits.Add("me/app", &githubtest.Commit{SHA: "a1"})
	pull(1, "open", time.Time{})
	pull(2, "closed", time.Time{})
	pull(3, "closed", began)
	f.Issues.Add("me/app", &githubtest.Issue{Number: 5, ID: 50, Title: "i", Author: "me", AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: began})
	f.Issues.Add("me/app", &githubtest.Issue{Number: 6, ID: 60, Title: "i", Author: "me", AuthorType: "User", State: "closed", CreatedAt: began, UpdatedAt: began})
	r := reader(t, f.Client(t, "ghp_test"))
	repos := map[string]forge.Repo{}
	for _, repo := range whole(t, "repositories", r.Repositories(t.Context(), []string{"me"})) {
		repos[repo.Path] = repo
	}
	f.Answer("GET /repos/me/app/issues/8", http.StatusGone, nil, `{"message":"This issue was deleted"}`)
	for _, route := range []string{"GET /repos/me/silent", "GET /repos/me/silent/issues/1", "GET /repos/me/silent/issues/2"} {
		f.Answer(route, http.StatusNotFound, nil, `{"message":"Not Found"}`)
	}
	f.Answer("GET /repos/me/broken/issues/1", http.StatusBadGateway, nil, `{"message":"bad"}`)

	asks := []struct {
		repo string
		kind forge.Kind
		n    int
		want sites.Fate
	}{
		{"me/app", forge.KindPullRequest, 1, sites.FateOpen},
		{"me/app", forge.KindPullRequest, 2, sites.FateClosed},
		{"me/app", forge.KindPullRequest, 3, sites.FateClosed},
		{"me/app", forge.KindPullRequest, 4, sites.FateGone},
		{"me/app", forge.KindIssue, 5, sites.FateOpen},
		{"me/app", forge.KindIssue, 6, sites.FateClosed},
		{"me/app", forge.KindIssue, 7, sites.FateGone},
		{"me/app", forge.KindIssue, 8, sites.FateGone},
		{"me/silent", forge.KindIssue, 1, sites.FateHidden},
		{"me/silent", forge.KindIssue, 2, sites.FateHidden},
		{"me/broken", forge.KindIssue, 1, sites.FateUnread},
	}
	in := make([]sites.ItemAsk, len(asks))
	for i, a := range asks {
		in[i] = sites.ItemAsk{Repo: repos[a.repo], Kind: a.kind, Number: a.n}
	}
	for i, got := range r.Ask(t.Context(), in) {
		a := asks[i]
		if got.Fate != a.want || (got.Reason != "") != (a.want == sites.FateUnread) || got.Asked.IsZero() || got.Ask.Number != a.n {
			t.Errorf("%s %s#%d = %+v, want %s", a.kind, a.repo, a.n, got, a.want)
		}
		if a.n == 1 && a.repo == "me/app" && (got.Item.Why != forge.Why{Review: true} || got.Item.Head != "a1") {
			t.Errorf("the open request = %+v, want it as it is, my review asked", got.Item)
		}
	}
	if n := f.Sent("GET /repos/me/silent/issues/2"); n != 0 {
		t.Errorf("a repository that does not answer was asked for each of its items (%d more)", n)
	}
}

func TestAskRuns(t *testing.T) {
	f := gitHub(t)
	f.AddRepo(&githubtest.Repo{Name: "silent", ID: 14, Owner: me, DefaultBranch: "main"})
	f.Actions.AddRun(&githubtest.WorkflowRun{
		Repo: "me/app", RepoID: 11, ID: 1, WorkflowID: 5, Path: ".github/workflows/ci.yaml", HeadBranch: "main", Event: "push",
		Status: "completed", Conclusion: "success", CreatedAt: began, UpdatedAt: began, StartedAt: began.Add(day),
	})
	r := reader(t, f.Client(t, "ghp_test"))
	var app, silent forge.Repo
	for _, repo := range whole(t, "repositories", r.Repositories(t.Context(), []string{"me"})) {
		switch repo.Path {
		case "me/app":
			app = repo
		case "me/silent":
			silent = repo
		}
	}
	f.Answer("GET /repos/me/silent", http.StatusNotFound, nil, `{"message":"Not Found"}`)
	got := r.AskRuns(t.Context(), []sites.RunAsk{{Repo: app, ID: 1}, {Repo: app, ID: 2}, {Repo: silent, ID: 3}})
	if a := got[0]; a.Reason != "" || a.Gone || a.Run.Verdict != forge.VerdictPassing || !a.Run.Started.Equal(began.Add(day)) || a.Run.RepoID != 11 {
		t.Errorf("run 1 = %+v, want its newest attempt, passed", a)
	}
	if a := got[1]; !a.Gone {
		t.Errorf("run 2 = %+v, want it gone", a)
	}
	if a := got[2]; a.Gone || a.Reason == "" {
		t.Errorf("run 3 = %+v, want it unread: its repository does not answer either", a)
	}
}
