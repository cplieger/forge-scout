package mergequeue_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/gitea/giteatest"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
)

var joined = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func places(t *testing.T, c *forgeapi.Client, ask *forge.InQueue) sites.List[forge.Place] {
	t.Helper()
	if !mergequeue.Offered(c) {
		t.Fatal("the site has no queues")
	}
	r, err := sites.NewReader(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	l := mergequeue.Source{}.Places(t.Context(), r, []forge.InQueue{*ask})[0]
	if l.Of != ask.Repo.Ref || l.Asked.IsZero() {
		t.Errorf("the list = %+v, want the repository and when it was asked", l)
	}
	return l
}

func TestPlacesAtGitHub(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1, Scopes: []string{"repo"}})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "team", ForgeID: 9, Kind: forgeapi.OwnerOrg}, DefaultBranch: "main", Push: true})
	seconds := 90
	for n, pr := range map[int]githubtest.PullRequest{
		1: {State: "OPEN", QueueEntry: &githubtest.QueueEntry{EnqueuedAt: joined, State: "AWAITING_CHECKS", Position: 2, Estimate: &seconds, Enqueuer: "her", EnqueuerType: "User"}},
		2: {State: "OPEN"},
		3: {State: "MERGED"},
	} {
		pr.Number, pr.HeadSHA, pr.BaseRef, pr.HeadRef, pr.MergeQueue = n, "a1", "main", "f", true
		f.Pulls.Add("team/app", &pr)
	}
	ref := (&forgeapi.RepoRef{Family: forgeapi.FamilyGitHub, Selector: "team/app", DisplayPath: "team/app"}).Encode()
	l := places(t, f.Client(t, "ghp_test"), &forge.InQueue{Repo: forge.Repo{ForgeID: 11, Ref: ref}, Numbers: []int{1, 2, 3, 4}})
	want := []forge.Place{
		{Number: 1, Entered: joined, Branch: "main", By: "her", State: forge.PlaceChecking, Position: 2, MergesIn: 90 * time.Second},
		{Number: 2},
		{Number: 3, Merged: true},
	}
	if !l.Whole() || !slices.Equal(l.Rows, want) {
		t.Errorf("the places = %+v (cut %q), want %+v", l.Rows, l.Cut, want)
	}
	if l := places(t, f.Client(t, "ghp_test"), &forge.InQueue{Repo: forge.Repo{ForgeID: 12, Ref: ref}, Numbers: []int{1}}); !l.Whole() || len(l.Rows) != 0 {
		t.Errorf("of another repository at the address = %+v, want none and no failure", l)
	}
	f.Answer("POST /graphql", 502, nil, "")
	if l := places(t, f.Client(t, "ghp_test"), &forge.InQueue{Repo: forge.Repo{ForgeID: 11, Ref: ref}, Numbers: []int{1}}); l.Whole() {
		t.Errorf("of a site that fails = %+v, want it cut", l)
	}
}

func TestPlacesAtGitLab(t *testing.T) {
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/app", Name: "app", ID: 11, DefaultBranch: "main", Visibility: "private", MergeTrains: true})
	for iid, state := range map[int]string{1: "opened", 2: "opened", 3: "merged"} {
		f.MergeRequests.Add(11, &gitlabtest.MergeRequest{IID: iid, State: state, Author: "her", SourceBranch: "f", TargetBranch: "main", HeadSHA: "a1", Title: "t"})
	}
	f.Merge.AddCar(11, &gitlabtest.Car{IID: 1, Status: "fresh", PipelineStatus: "running", PipelineID: 5, User: "her", CreatedAt: joined})
	r, err := sites.NewReader(t.Context(), f.Client(t, "glpat-test"))
	if err != nil {
		t.Fatal(err)
	}
	repo := r.Repositories(t.Context(), []string{"team"})[0].Rows[0]
	before := len(f.Requests())
	l := places(t, f.Client(t, "glpat-test"), &forge.InQueue{Repo: repo, Numbers: []int{1, 2, 3}, Stood: []int{3}})
	want := []forge.Place{{Number: 1, Entered: joined, Branch: "main", By: "her", State: forge.PlaceChecking, Position: 1}, {Number: 3, Merged: true}, {Number: 2}}
	if !l.Whole() || !slices.Equal(l.Rows, want) {
		t.Errorf("the places = %+v (cut %q), want %+v", l.Rows, l.Cut, want)
	}
	for _, q := range f.Requests()[before:] {
		if strings.Contains(q.Route, "merge_requests/2") {
			t.Errorf("%s asks for one that nobody has seen on the train", q.Route)
		}
	}
}

func TestGiteaHasNoQueues(t *testing.T) {
	f := giteatest.New(t, forgeapi.ProductGitea)
	f.SetUser(&giteatest.User{Login: "me", ID: 1})
	if mergequeue.Offered(f.Client(t, "gitea-test")) {
		t.Error("Gitea has no merge queues")
	}
}

// TestTheQueueSaysHow asks for a method, which only GitLab can hold against anything.
func TestTheQueueSaysHow(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1, Scopes: []string{"repo"}})
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test"))
	if err != nil {
		t.Fatal(err)
	}
	ref := (&forgeapi.RepoRef{Family: forgeapi.FamilyGitHub, Selector: "team/app", DisplayPath: "team/app"}).Encode()
	before := len(f.Requests())
	_, err = mergequeue.Merge(t.Context(), r, &forge.Item{RepoRef: ref, RepoID: 11, Number: 1}, &sites.Merge{Head: "a1", Target: "main", Method: "squash", ByQueue: true})
	if fe, ok := errors.AsType[*forgeapi.Error](err); !ok || fe.Code != forgeapi.CodeStrategyNotAllowed || len(f.Requests()) != before {
		t.Errorf("Merge = %v after %d requests, want it refused before any", err, len(f.Requests())-before)
	}
}

// TestAnAnswerThatIsLost has the site take the merge and say nothing.
func TestAnAnswerThatIsLost(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1, Scopes: []string{"repo"}})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "team", ForgeID: 9, Kind: forgeapi.OwnerOrg}, DefaultBranch: "main", Push: true})
	f.Pulls.Add("team/app", &githubtest.PullRequest{Number: 1, State: "OPEN", HeadSHA: "a1b2c3d4", BaseRef: "main", HeadRef: "f", MergeQueue: true, Mergeable: "MERGEABLE", MergeState: "CLEAN"})
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test"))
	if err != nil {
		t.Fatal(err)
	}
	ref := (&forgeapi.RepoRef{Family: forgeapi.FamilyGitHub, Selector: "team/app", DisplayPath: "team/app"}).Encode()
	it := &forge.Item{RepoRef: ref, RepoID: 11, Number: 1}
	f.Answer("PUT /repos/team/app/pulls/1/merge-async", 502, nil, "")
	if m, err := mergequeue.Merge(t.Context(), r, it, &sites.Merge{Head: "a1b2c3d4", Target: "main", ByQueue: true}); err != nil || !m.Waits {
		t.Errorf("Merge = %+v, %v, want an end that is looked for", m, err)
	}
	if m, err := mergequeue.Merged(t.Context(), r, &forge.Repo{Ref: ref, ForgeID: 11}, 1, "", false); err != nil || !m.Waits {
		t.Errorf("while the site shows nothing = %+v, %v", m, err)
	}
}
