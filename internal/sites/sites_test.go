package sites_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/gitea/giteatest"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
)

var began = time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func reader(t *testing.T, c *forgeapi.Client) *sites.Reader {
	t.Helper()
	r, err := sites.NewReader(t.Context(), c)
	if err != nil {
		t.Fatalf("NewReader = %v", err)
	}
	return r
}

// whole fails t where a list was cut, and answers every row.
func whole[T any](t *testing.T, what string, lists []sites.List[T]) (rows []T) {
	t.Helper()
	for i := range lists {
		if !lists[i].Whole() || lists[i].Asked.IsZero() {
			t.Errorf("%s of %q was cut: %q (asked %v)", what, lists[i].Of, lists[i].Cut, lists[i].Asked)
		}
		rows = append(rows, lists[i].Rows...)
	}
	return rows
}

// items is each list's rows, for whole.
func items(lists []sites.ItemList) []sites.List[forge.Item] {
	out := make([]sites.List[forge.Item], len(lists))
	for i := range lists {
		out[i] = lists[i].List
	}
	return out
}

func find(t *testing.T, items []forge.Item, kind forge.Kind, repo string, number int) forge.Item {
	t.Helper()
	i := slices.IndexFunc(items, func(i forge.Item) bool { return i.Kind == kind && i.Repo == repo && i.Number == number })
	if i < 0 {
		t.Fatalf("no %s %s#%d among %d items", kind, repo, number, len(items))
	}
	return items[i]
}

var me = forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}

func gitHub(t *testing.T) *githubtest.Fake {
	t.Helper()
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	other := forgeapi.Owner{Login: "other", ForgeID: 2, Kind: forgeapi.OwnerUser}
	f.Owners.Add(other)
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: me, DefaultBranch: "main", HasIssues: true, Push: true})
	f.AddRepo(&githubtest.Repo{Name: "old", ID: 12, Owner: me, DefaultBranch: "main", Archived: true, Private: true})
	f.AddRepo(&githubtest.Repo{Name: "theirs", ID: 21, Owner: other, DefaultBranch: "main", HasIssues: true})
	return f
}

func TestGitHubItems(t *testing.T) {
	f := gitHub(t)
	f.Pulls.Add("me/app", &githubtest.PullRequest{
		Number: 1, Title: "mine", Author: "me", AuthorType: "User", HeadRef: "x", BaseRef: "main", HeadSHA: "a1", State: "open",
		Mergeable: "MERGEABLE", MergeState: "CLEAN", CreatedAt: began, UpdatedAt: began.Add(day), Comments: 2, Labels: []githubtest.Label{{Name: "bug"}},
	})
	f.Commits.Add("me/app", &githubtest.Commit{SHA: "a1"})
	f.Pulls.Add("me/app", &githubtest.PullRequest{
		Number: 2, Title: "robot", Author: "renovate", AuthorType: "Bot", HeadRef: "y", BaseRef: "main", HeadSHA: "b2", State: "open", CreatedAt: began, UpdatedAt: began,
	})
	f.Commits.Add("me/app", &githubtest.Commit{SHA: "b2"})
	f.Commits.AddStatus("me/app", "b2", &githubtest.Status{Context: "ci", State: "failure"})
	f.Pulls.Add("other/theirs", &githubtest.PullRequest{
		Number: 7, Title: "review me", Author: "other", AuthorType: "User", HeadRef: "z", BaseRef: "main", HeadSHA: "c3", State: "open",
		Requested: []string{"me"}, CreatedAt: began, UpdatedAt: began,
	})
	f.Commits.Add("other/theirs", &githubtest.Commit{SHA: "c3"})
	f.Issues.Add("other/theirs", &githubtest.Issue{Number: 9, ID: 90, Title: "I asked", Author: "me", AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: began})

	r := reader(t, f.Client(t, "ghp_test"))
	if r.Login() != "me" || r.NeedsPullRequests() {
		t.Errorf("Login = %q, NeedsPullRequests = %v, want me and lists that name each commit", r.Login(), r.NeedsPullRequests())
	}
	items := whole(t, "items", items(r.Items(t.Context(), []string{"me"}, nil)))

	mine := find(t, items, forge.KindPullRequest, "me/app", 1)
	if mine.Checks != forge.VerdictNone || mine.Mergeable != forge.Yes || mine.Head != "a1" || mine.Target != "main" || mine.RepoID != 11 ||
		!mine.Why.Opened || !slices.Equal(mine.Labels, []string{"bug"}) || !mine.Updated.Equal(began.Add(day)) || mine.Robot != forge.No {
		t.Errorf("my pull request = %+v, want mine, without checks and ready to merge", mine)
	}
	robot := find(t, items, forge.KindPullRequest, "me/app", 2)
	if robot.Checks != forge.VerdictFailing || robot.Robot != forge.Yes || robot.Why != (forge.Why{Owner: true}) {
		t.Errorf("the robot's = %+v, want failing checks and nothing of mine but the repository", robot)
	}
	if review := find(t, items, forge.KindPullRequest, "other/theirs", 7); review.Why != (forge.Why{Review: true}) {
		t.Errorf("the review asked of me is kept for %+v", review.Why)
	}
	if asked := find(t, items, forge.KindIssue, "other/theirs", 9); asked.Why != (forge.Why{Opened: true}) {
		t.Errorf("my issue elsewhere is kept for %+v", asked.Why)
	}
}

func TestGitHubRepositoriesAndRuns(t *testing.T) {
	f := gitHub(t)
	add := func(id int64, at time.Time, event, branch, status, conclusion string) {
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: ".github/workflows/ci.yaml", Name: "ci", HeadBranch: branch,
			HeadSHA: "a1", Event: event, Status: status, Conclusion: conclusion, CreatedAt: at, UpdatedAt: at,
		})
	}
	f.Actions.AddWorkflow("me/app", &githubtest.Workflow{ID: 5, Name: "ci", Path: ".github/workflows/ci.yaml", State: "active"})
	add(1, began.Add(-day), "push", "main", "completed", "success")
	add(2, began.Add(time.Hour), "push", "main", "completed", "failure")
	add(3, began.Add(2*time.Hour), "pull_request", "main", "completed", "failure")
	add(4, began.Add(3*time.Hour), "push", "main", "completed", "cancelled")
	add(5, began.Add(4*time.Hour), "push", "v1.2.3", "in_progress", "")
	add(6, began.Add(5*time.Hour), "workflow_dispatch", "main", "waiting", "")

	r := reader(t, f.Client(t, "ghp_test"))
	repos := whole(t, "repositories", r.Repositories(t.Context(), []string{"me"}))
	if len(repos) != 2 {
		t.Fatalf("Repositories = %+v, want both of mine", repos)
	}
	slices.SortFunc(repos, func(a, b forge.Repo) int { return int(a.ForgeID - b.ForgeID) })
	if app := repos[0]; app.Path != "me/app" || app.DefaultBranch != "main" || app.Owner != "me" || app.Archived || app.Private {
		t.Errorf("app = %+v", app)
	}
	if old := repos[1]; !old.Archived || !old.Private {
		t.Errorf("old = %+v, want archived and private", old)
	}
	runs := whole(t, "runs", r.Runs(t.Context(), []sites.RunsAsk{{Repo: repos[0], Since: began}}))
	got := map[int64][3]string{}
	for _, run := range runs {
		got[run.ID] = [3]string{string(run.Verdict), string(run.Trigger), run.Branch}
		if run.RepoID != 11 || run.Workflow != ".github/workflows/ci.yaml" || run.Started.IsZero() || run.Number != run.ID || run.Waiting != (run.ID == 6) {
			t.Errorf("run %d = %+v", run.ID, run)
		}
	}
	want := map[int64][3]string{
		2: {"failing", "push", "main"}, 3: {"failing", "pull_request", "main"}, 4: {"cancelled", "push", "main"},
		5: {"pending", "push", "v1.2.3"}, 6: {"pending", "manual", "main"},
	}
	if len(got) != len(want) {
		t.Errorf("Runs = %v, want those since the day began: %v", got, want)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("run %d = %v, want %v", id, got[id], w)
		}
	}
}

// TestAListThatFailsSaysSo keeps one repository's refusal at that one.
func TestAListThatFailsSaysSo(t *testing.T) {
	f := gitHub(t)
	f.AddRepo(&githubtest.Repo{Name: "second", ID: 13, Owner: me, DefaultBranch: "main"})
	r := reader(t, f.Client(t, "ghp_test"))
	repos := whole(t, "repositories", r.Repositories(t.Context(), []string{"me"}))
	f.Answer("GET /repos/me/second/actions/runs", http.StatusForbidden, nil, `{"message":"no"}`)
	asks := make([]sites.RunsAsk, len(repos))
	for i, repo := range repos {
		asks[i] = sites.RunsAsk{Repo: repo, Since: began}
	}
	for i, l := range r.Runs(t.Context(), asks) {
		if bad := repos[i].Path == "me/second"; l.Whole() == bad || l.Of != repos[i].Ref {
			t.Errorf("runs of %s: cut %q, of %q", repos[i].Path, l.Cut, l.Of)
		}
	}
	for _, l := range r.Repositories(t.Context(), []string{"nobody"}) {
		if l.Whole() {
			t.Error("an owner that does not exist reads as one without repositories")
		}
	}
}

func TestGitLab(t *testing.T) {
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1, NamespaceID: 101})
	f.Add(gitlabtest.Namespace{Path: "team", ID: 200, Kind: forgeapi.OwnerOrg})
	f.AddProject(&gitlabtest.Project{Path: "team/app", Name: "app", ID: 11, DefaultBranch: "main", AccessLevel: 40, IssuesEnabled: true, Visibility: "private"})
	f.MergeRequests.Add(11, &gitlabtest.MergeRequest{
		IID: 1, Title: "mine", Author: "me", SourceBranch: "x", TargetBranch: "main", HeadSHA: "a1", State: "opened", Mergeable: true,
		DetailedMergeStatus: "MERGEABLE", PipelineStatus: "FAILED", CreatedAt: began, UpdatedAt: began,
	})
	for id, status := range map[int64]string{5: "failed", 6: "canceled", 7: "manual"} {
		at := began.Add(time.Duration(id) * time.Hour)
		f.Pipelines.Add(11, &gitlabtest.Pipeline{ID: id, IID: id, Ref: "main", SHA: "a1", Status: status, Source: "push", CreatedAt: at, UpdatedAt: at})
	}

	r := reader(t, f.Client(t, "glpat-test"))
	if !r.NeedsPullRequests() {
		t.Fatal("GitLab's long lists name no checks, so its projects have to be read")
	}
	repos := whole(t, "repositories", r.Repositories(t.Context(), []string{"team"}))
	if len(repos) != 1 || repos[0].DefaultBranch != "main" || !repos[0].Private {
		t.Fatalf("Repositories = %+v", repos)
	}
	if it := find(t, whole(t, "items", items(r.Items(t.Context(), []string{"team"}, nil))), forge.KindPullRequest, "team/app", 1); it.Checks != forge.VerdictUnknown || it.Mergeable != forge.NotKnown {
		t.Errorf("from the long list = %+v, want checks and merge state not known, never none", it)
	}
	if it := find(t, whole(t, "pull requests", items(r.InRepositories(t.Context(), forge.KindPullRequest, repos, nil))), forge.KindPullRequest, "team/app", 1); it.Checks != forge.VerdictFailing || !it.Why.Opened || !it.Why.Owner {
		t.Errorf("from the project = %+v, want failing checks", it)
	}
	got := map[int64]forge.Verdict{}
	for _, run := range whole(t, "runs", r.Runs(t.Context(), []sites.RunsAsk{{Repo: repos[0], Since: began}})) {
		got[run.ID] = run.Verdict
		if run.Waiting != (run.ID == 7) {
			t.Errorf("pipeline %d waits = %v", run.ID, run.Waiting)
		}
	}
	if got[5] != forge.VerdictFailing || got[6] != forge.VerdictCancelled || got[7] != forge.VerdictPending || len(got) != 3 {
		t.Errorf("pipelines = %v, want failing, cancelled and waiting", got)
	}
}

func TestGiteaAndForgejo(t *testing.T) {
	const sha = "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1"
	for _, product := range []forgeapi.Product{forgeapi.ProductGitea, forgeapi.ProductForgejo} {
		t.Run(product.String(), func(t *testing.T) {
			f := giteatest.New(t, product)
			f.SetUser(&giteatest.User{Login: "me", ID: 1})
			f.AddRepo(&giteatest.Repo{Owner: "me", Name: "app", ID: 11, DefaultBranch: "main", HasIssues: true, Push: true})
			f.Checks.AddCommit("me/app", &giteatest.Commit{SHA: sha})
			f.Checks.AddStatus("me/app", sha, &giteatest.Status{Context: "ci", State: "failure"})
			f.Pulls.Add("me/app", &giteatest.PullRequest{
				Number: 1, Title: "mine", Author: "me", HeadRef: "x", HeadSHA: sha, BaseRef: "main", State: "open", Mergeable: true, CreatedAt: began, UpdatedAt: began,
			})
			r := reader(t, f.Client(t, "token"))
			repos := whole(t, "repositories", r.Repositories(t.Context(), []string{"me"}))
			if len(repos) != 1 || !r.NeedsPullRequests() {
				t.Fatalf("Repositories = %+v, NeedsPullRequests = %v", repos, r.NeedsPullRequests())
			}
			if it := find(t, whole(t, "pull requests", items(r.InRepositories(t.Context(), forge.KindPullRequest, repos, nil))), forge.KindPullRequest, "me/app", 1); it.Checks != forge.VerdictFailing || it.Head != sha {
				t.Errorf("my pull request = %+v, want failing checks on its commit", it)
			}
		})
	}
}

func TestWhoIsMeantAndWhoSpokeLast(t *testing.T) {
	f := gitHub(t)
	said := func(who, kind string, h int) githubtest.Word {
		return githubtest.Word{Author: who, AuthorType: kind, At: began.Add(time.Duration(h) * time.Hour)}
	}
	issue := func(n int, author string, assignees []string, words ...githubtest.Word) {
		f.Issues.Add("other/theirs", &githubtest.Issue{
			Number: n, ID: int64(n), Title: "t", Author: author, AuthorType: "User", State: "open", CreatedAt: began, UpdatedAt: began,
			Assignees: assignees, Comments: len(words), LastComments: words,
		})
	}
	issue(1, "me", nil, said("me", "User", 1), said("her", "User", 2), said("renovate", "Bot", 3))
	issue(2, "me", nil, said("her", "User", 1), said("me", "User", 2))
	issue(3, "me", nil)
	issue(4, "her", []string{"me"}, said("her", "User", 1))
	robots := make([]githubtest.Word, 10)
	for i := range robots {
		robots[i] = said("renovate", "Bot", i)
	}
	issue(5, "me", nil, robots...)
	items := whole(t, "items", items(reader(t, f.Client(t, "ghp_test")).Items(t.Context(), nil, nil)))
	for n, want := range map[int]struct {
		why  forge.Why
		word *forge.Word
	}{
		1: {forge.Why{Opened: true}, &forge.Word{By: "her", At: began.Add(2 * time.Hour)}},
		2: {forge.Why{Opened: true}, &forge.Word{By: "me", At: began.Add(2 * time.Hour)}},
		3: {forge.Why{Opened: true}, &forge.Word{}},
		4: {forge.Why{Assigned: true}, &forge.Word{By: "her", At: began.Add(time.Hour)}},
		5: {forge.Why{Opened: true}, nil},
	} {
		got := find(t, items, forge.KindIssue, "other/theirs", n)
		if got.Why != want.why || (got.LastWord == nil) != (want.word == nil) || got.LastWord != nil && (got.LastWord.By != want.word.By || !got.LastWord.At.Equal(want.word.At)) {
			t.Errorf("issue %d is kept for %+v with last word %+v, want %+v and %+v", n, got.Why, got.LastWord, want.why, want.word)
		}
	}
}

func TestItemsSinceATimeAreThoseThatChanged(t *testing.T) {
	f := gitHub(t)
	for n, state := range []string{"open", "open", "closed", "closed"} {
		at := began.Add(time.Duration(n%2) * time.Hour)
		f.Issues.Add("me/app", &githubtest.Issue{Number: 50 + n, ID: int64(50 + n), Title: "t", Author: "her", AuthorType: "User", State: state, CreatedAt: began, UpdatedAt: at})
	}
	r := reader(t, f.Client(t, "ghp_test"))
	for _, l := range r.Items(t.Context(), []string{"me"}, func(*sites.ItemList) time.Time { return began.Add(time.Minute) }) {
		if !l.Whole() {
			t.Fatalf("a list was cut by %q", l.Cut)
		}
		if !l.For.Owner || l.Kind != forge.KindIssue {
			continue
		}
		if len(l.Rows) != 1 || l.Rows[0].Number != 51 || len(l.Ended) != 1 || l.Ended[0].Number != 53 || !l.Newest.Equal(began.Add(time.Hour)) {
			t.Errorf("open %+v, ended %v, newest %v, want 51, 53 and an hour later", l.Rows, l.Ended, l.Newest)
		}
	}
}

func TestAListIsBoundByItsRows(t *testing.T) {
	for name, tc := range map[string]struct {
		perPage, pages, rows int
		cut                  string
	}{
		"twenty a page":       {perPage: 20, pages: 60, rows: 1200},
		"more than the bound": {perPage: 100, pages: 60, rows: 5000, cut: "too_many_rows"},
		"empty pages":         {pages: 10_000, cut: "too_many_rows"},
	} {
		t.Run(name, func(t *testing.T) {
			n := 0
			l := sites.Walk(t.Context(), "", func(v *int) int { return *v }, func(context.Context, ...forgeapi.ListOption) (forgeapi.Page[int], error) {
				n++
				page := forgeapi.Page[int]{Items: make([]int, tc.perPage)}
				if n < tc.pages {
					page.Next = "more"
				}
				return page, nil
			})
			if len(l.Rows) != tc.rows || l.Cut != tc.cut {
				t.Errorf("Walk = %d rows, cut %q, want %d and %q", len(l.Rows), l.Cut, tc.rows, tc.cut)
			}
		})
	}
}
