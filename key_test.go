package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/gitea/giteatest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
)

// elsewhere is a site beside GitHub, and what the story of TestASiteByItsKey
// needs of it.
type elsewhere struct {
	conn  forgeapi.Connection
	opts  []forgeapi.Option
	repo  func(id int64, path string)
	pull  func(id int64, path string, number int, title, checks string, mergeable bool)
	issue func(id int64, path string, number int, title, author string)
	site  func() *forgeapi.Client     // to change something there
	mine  func(id int64, path string) // what is asked of ann there
	bare  func()                      // a repository of ann with everything switched off
	run   func(id int64, path string, run int64, age time.Duration, passed bool)
	fail  func()
	say   func(route string, status int) // instead of what it holds
}

func sha(n int64) string { return fmt.Sprintf("%040x", n+1000) }

func gitLab(t *testing.T) *elsewhere {
	t.Helper()
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{ID: 5, NamespaceID: 50, Username: "ann", Name: "Ann", Scopes: []string{"read_api"}})
	f.Add(gitlabtest.Namespace{ID: 50, Path: "ann", Name: "Ann", UserID: 5, Kind: forgeapi.OwnerUser})
	f.Add(gitlabtest.Namespace{ID: 70, Path: "tools", Name: "Tools", Kind: forgeapi.OwnerOrg})
	f.Add(gitlabtest.Namespace{ID: 71, Path: "tools/small", Name: "Small", Kind: forgeapi.OwnerOrg})
	merge := func(id int64, n int, title, state, checks string, mergeable bool) {
		status := map[bool]string{true: "MERGEABLE", false: "NOT_APPROVED"}[mergeable]
		f.MergeRequests.Add(id, &gitlabtest.MergeRequest{
			IID: n, Title: title, State: state, Author: "ann", SourceBranch: "topic", TargetBranch: "main", HeadSHA: sha(int64(n)),
			DetailedMergeStatus: status, Mergeable: mergeable, PipelineStatus: map[string]string{"failure": "FAILED", "success": "SUCCESS"}[checks], CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day),
		})
	}
	conn, opts := f.Connection()
	return &elsewhere{
		conn: conn, opts: opts, site: func() *forgeapi.Client { return f.Client(t, "token") },
		repo: func(id int64, path string) {
			f.AddProject(&gitlabtest.Project{ID: id, Path: path, Name: path[strings.LastIndex(path, "/")+1:], DefaultBranch: "main", Visibility: "private", AccessLevel: 40, IssuesEnabled: true, CreatedAt: ago(90 * day), LastActivityAt: ago(day)})
		},
		mine: func(id int64, _ string) {
			one := gitlabtest.MergeRequest{State: "opened", Author: "bob", SourceBranch: "topic", TargetBranch: "main", DetailedMergeStatus: "NOT_APPROVED", CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)}
			one.IID, one.Title, one.HeadSHA, one.Reviewers = 21, "please review", sha(21), []gitlabtest.Reviewer{{UserID: 5, Username: "ann", State: "UNREVIEWED"}}
			f.MergeRequests.Add(id, &one)
			one.IID, one.Title, one.HeadSHA, one.Reviewers = 22, "reviewed", sha(22), []gitlabtest.Reviewer{{UserID: 5, Username: "ann", State: "APPROVED"}}
			f.MergeRequests.Add(id, &one)
			one.IID, one.Title, one.HeadSHA, one.Reviewers, one.Assignees = 23, "please finish", sha(23), nil, []string{"ann"}
			f.MergeRequests.Add(id, &one)
			f.Issues.Add(id, &gitlabtest.Issue{ID: 524, IID: 24, Title: "please do", State: "opened", IssueType: "issue", Author: "ann", Assignees: []string{"ann"}, CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)})
		},
		bare: func() {
			f.AddProject(&gitlabtest.Project{ID: 9, Path: "ann/bare", Name: "bare", DefaultBranch: "main", Visibility: "private", AccessLevel: 50, NoMergeRequests: true, NoBuilds: true})
		},
		issue: func(id int64, _ string, n int, title, author string) {
			f.Issues.Add(id, &gitlabtest.Issue{ID: 500 + int64(n), IID: n, Title: title, State: "opened", IssueType: "issue", Author: author, CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)})
		},
		pull: func(id int64, _ string, n int, title, checks string, mergeable bool) {
			merge(id, n, title, "opened", checks, mergeable)
		},
		run: func(id int64, _ string, run int64, age time.Duration, passed bool) {
			f.Pipelines.Add(id, &gitlabtest.Pipeline{
				ID: run, IID: run, Ref: "main", SHA: sha(run), Source: "push", Status: map[bool]string{true: "success", false: "failed"}[passed], CreatedAt: ago(age), UpdatedAt: ago(age),
			})
		},
		say: func(route string, status int) { f.Answer(route, status, nil, `{"message":"no"}`) },
		fail: func() {
			f.Answer("POST /graphql", http.StatusBadGateway, nil, "")
			f.Answer("GET /merge_requests", http.StatusBadGateway, nil, "")
		},
	}
}

func giteaLike(product forgeapi.Product) func(t *testing.T) *elsewhere {
	return giteaOf(product, map[forgeapi.Product]string{forgeapi.ProductGitea: "28.4.0"}[product])
}

func giteaOf(product forgeapi.Product, version string) func(t *testing.T) *elsewhere {
	return func(t *testing.T) *elsewhere {
		t.Helper()
		f := giteatest.New(t, product)
		if version != "" {
			f.SetVersion(version)
		}
		f.SetUser(&giteatest.User{ID: 5, Login: "ann"})
		f.AddOrg(giteatest.Org{ID: 7, Login: "tools", Visibility: "private"})
		conn, opts := f.Connection()
		return &elsewhere{
			conn: conn, opts: opts, site: func() *forgeapi.Client { return f.Client(t, "token") },
			repo: func(id int64, path string) {
				owner, name, _ := strings.Cut(path, "/")
				f.AddRepo(&giteatest.Repo{ID: id, Owner: owner, Name: name, DefaultBranch: "main", Private: true, Push: true, HasIssues: true, CreatedAt: ago(90 * day), UpdatedAt: ago(day)})
				f.Pulls.AddBranch(path, &giteatest.Branch{Name: "main"})
			},
			mine: func(_ int64, path string) {
				one := giteatest.PullRequest{State: "open", Author: "bob", HeadRef: "topic", BaseRef: "main", BaseSHA: sha(0), MergeBase: sha(0), CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)}
				for n, title := range map[int]string{21: "please review", 22: "reviewed", 23: "please finish"} {
					one.Number, one.Title, one.HeadSHA = n, title, sha(int64(n))
					one.Requested, one.Assignees = map[int][]string{21: {"ann"}}[n], map[int][]string{23: {"ann"}}[n]
					f.Checks.AddCommit(path, &giteatest.Commit{SHA: one.HeadSHA})
					f.Pulls.Add(path, &one)
				}
				f.Issues.Add(path, &giteatest.Issue{ID: 524, Number: 24, Title: "please do", State: "open", Author: "ann", Assignees: []string{"ann"}, CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)})
			},
			issue: func(_ int64, path string, n int, title, author string) {
				f.Issues.Add(path, &giteatest.Issue{ID: 500 + int64(n), Number: n, Title: title, State: "open", Author: author, CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)})
			},
			pull: func(_ int64, path string, n int, title, checks string, mergeable bool) {
				f.Checks.AddCommit(path, &giteatest.Commit{SHA: sha(int64(n))})
				if checks != "" {
					f.Checks.AddStatus(path, sha(int64(n)), &giteatest.Status{ID: int64(n), Context: "ci", State: checks, CreatedAt: ago(2 * day), UpdatedAt: ago(2 * day)})
				}
				f.Pulls.Add(path, &giteatest.PullRequest{
					Number: n, Title: title, State: "open", Author: "ann", HeadRef: "topic", HeadSHA: sha(int64(n)), BaseRef: "main", BaseSHA: sha(0), MergeBase: sha(0),
					Mergeable: mergeable, CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day),
				})
			},
			run: func(_ int64, path string, run int64, age time.Duration, passed bool) {
				one := &giteatest.Run{
					ID: run, Number: run, WorkflowID: "ci.yaml", Ref: "main", SHA: sha(run), Event: "push", Attempt: 1,
					Status: map[bool]string{true: "success", false: "failure"}[passed], CreatedAt: ago(age), UpdatedAt: ago(age), StartedAt: ago(age), StoppedAt: ago(age - time.Minute),
				}
				if strings.HasPrefix(version, "1.") {
					one.CreatedAt, one.UpdatedAt = time.Time{}, time.Time{} // it came with 28
				}
				f.Checks.AddRun(path, one)
			},
			say:  func(route string, status int) { f.Answer(route, status, nil, `{"message":"no"}`) },
			fail: func() { f.Answer("GET /repos/issues/search", http.StatusBadGateway, nil, "") },
		}
	}
}

// TestASiteByItsKey plays the same story on every site: connect it, read it,
// and see the same list.
func TestASiteByItsKey(t *testing.T) {
	for name, site := range map[string]func(*testing.T) *elsewhere{
		"gitlab": gitLab, "gitea": giteaLike(forgeapi.ProductGitea), "forgejo": giteaLike(forgeapi.ProductForgejo),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			e := site(t)
			w.other = map[string]*elsewhere{"https://code.example": e}
			e.repo(1, "ann/app")
			e.repo(2, "tools/kit")
			e.repo(3, "tools/quiet")
			mine := 1
			if e.bare != nil {
				e.bare()
				mine++
			}
			e.pull(1, "ann/app", 1, "broken", "failure", false)
			e.pull(1, "ann/app", 2, "good", "success", true)
			e.pull(2, "tools/kit", 3, "in the group", "success", true)
			e.run(2, "tools/kit", 100, 3*day, true)
			e.run(2, "tools/kit", 101, 2*day, false)
			e.run(1, "ann/app", 102, day, true)

			e.issue(1, "ann/app", 11, "asked by bob", "bob")
			e.issue(2, "tools/kit", 12, "asked in the group", "bob")
			e.issue(2, "tools/kit", 13, "my own", "ann")

			ask := app.SiteConnect{Server: "https://code.example/", Key: "a-token", Accounts: []string{"ann", "tools"}, Try: true}
			got := connected(t, w.call(t, "POST", "/api/sites", ask))
			want := []app.SiteAccount{{Account: "ann", Repositories: mine}, {Account: "tools", Repositories: 2}}
			if got.ID != 0 || got.Product != name || got.Login != "ann" || !slices.Equal(got.Accounts, want) {
				t.Fatalf("a try = %+v", got)
			}
			if n := len(get[app.SiteList](t, w, "/api/sites").Items); n != 0 {
				t.Errorf("a try kept %d sites", n)
			}
			ask.Try = false
			if got = connected(t, w.call(t, "POST", "/api/sites", ask)); got.ID != 1 {
				t.Fatalf("connected = %+v", got)
			}
			w.mustRead(t, 1)
			list := w.expect(t, "at first", failing(name)+": main_fails", "broken: checks_fail", "asked by bob: from_others", "asked in the group: from_others", "good: ready", "in the group: ready")
			if len(list.Missing) != 0 || list.AsOf == nil {
				t.Errorf("missing %q, as_of %v", list.Missing, list.AsOf)
			}
			if f := list.Items[0]; f.Repository != "tools/kit" || f.Failures == nil || f.Failures.Count != 1 || f.Failures.AtLeast {
				t.Errorf("the failing one = %+v", f)
			}

			e.run(2, "tools/kit", 103, day/2, true)
			closeIssue(t, e.site(), "tools/kit", 12)
			w.mustRead(t, 1)
			w.expect(t, "it passes again", "broken: checks_fail", "asked by bob: from_others", "good: ready", "in the group: ready")

			e.fail()
			if got := w.read(t, 1); got[0] != "failed unreachable" {
				t.Fatalf("a site that does not answer = %q\n%s", got, w.log.text())
			}
			list = w.expect(t, "stopped", "broken: checks_fail", "asked by bob: from_others", "good: ready", "in the group: ready")
			if !slices.Contains(list.Missing, "code.example/ann: pulls") {
				t.Errorf("missing = %q", list.Missing)
			}
			if strings.Contains(w.log.text(), "a-token") {
				t.Error("the log holds the key")
			}
		})
	}
}

func closeIssue(t *testing.T, c *forgeapi.Client, repo string, number int) {
	t.Helper()
	ref, err := forgeapi.RepoAt(c.Caps().Family, repo)
	if err == nil {
		_, err = c.CloseIssue(t.Context(), ref, forgeapi.IssueRef{Number: number}, forgeapi.IssueClose{})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// TestAskedOfYou holds that what is asked of a person by name stands before what
// merely came from somebody else, on every site.
func TestAskedOfYou(t *testing.T) {
	for name, site := range map[string]func(*testing.T) *elsewhere{
		"gitlab": gitLab, "gitea": giteaLike(forgeapi.ProductGitea), "forgejo": giteaLike(forgeapi.ProductForgejo),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			e := site(t)
			w.other = map[string]*elsewhere{"https://code.example": e}
			e.repo(1, "ann/app")
			e.mine(1, "ann/app")
			connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example", Key: "k"}))
			w.mustRead(t, 1)
			w.expect(t, "asked of ann", "please review: review_asked from_others", "please do: assigned", "please finish: assigned from_others", "reviewed: from_others")
			if a := w.call(t, "PUT", "/api/sites/1", app.SiteEdit{You: "carl"}); a.status != http.StatusNoContent {
				t.Fatalf("read for carl = %d %s", a.status, a.body)
			}
			w.expect(t, "asked of nobody else", "please do: from_others", "please review: from_others", "reviewed: from_others", "please finish: from_others")
		})
	}
}

// failing is the name of the failing workflow: GitLab has one pipeline for
// each repository.
func failing(product string) string {
	if product == "gitlab" {
		return "Pipeline"
	}
	return "ci"
}

func connected(t *testing.T, a answer) app.SiteConnected {
	t.Helper()
	var out app.SiteConnected
	if err := json.Unmarshal([]byte(a.body), &out); err != nil || a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	return out
}

// TestASiteThatDoesNotFit holds that each mistake has a name, and that nothing
// is kept of it.
func TestASiteThatDoesNotFit(t *testing.T) {
	w := newWorld(t)
	e := gitLab(t)
	e.repo(1, "ann/app")
	w.other = map[string]*elsewhere{"https://code.example": e}
	for name, c := range map[string]struct {
		ask  app.SiteConnect
		want string
	}{
		"no address":        {app.SiteConnect{Server: "code.example", Key: "k"}, `"path":"server"`},
		"with a name in it": {app.SiteConnect{Server: "https://me:pw@code.example", Key: "k"}, `"path":"server"`},
		"no such port":      {app.SiteConnect{Server: "https://code.example:99999", Key: "k"}, `"path":"server"`},
		"plain http":        {app.SiteConnect{Server: "http://code.example", Key: "k"}, "site_unencrypted"},
		"no such account":   {app.SiteConnect{Server: "https://code.example", Key: "k", Accounts: []string{"nobody"}}, `"account":"nobody"`},
	} {
		if a := w.call(t, "POST", "/api/sites", c.ask); a.status/100 != 4 || !strings.Contains(a.body, c.want) || strings.Contains(a.body, "pw") {
			t.Errorf("%s = %d %s, want %s", name, a.status, a.body, c.want)
		}
	}
	if n := len(get[app.SiteList](t, w, "/api/sites").Items); n != 0 {
		t.Errorf("%d sites were kept", n)
	}
	good := app.SiteConnect{Server: "https://code.example", Key: "k"}
	connected(t, w.call(t, "POST", "/api/sites", good))
	if a := w.call(t, "POST", "/api/sites", good); a.status != http.StatusConflict || !strings.Contains(a.body, "site_taken") {
		t.Errorf("the same account again = %d %s", a.status, a.body)
	}
	if a := w.call(t, "PUT", "/api/sites/1/key", app.SiteKey{Key: "another"}); a.status != http.StatusNoContent {
		t.Errorf("a new key of the same person = %d %s", a.status, a.body)
	}
	w.mustRead(t, 1)
}

// TestASiteTooOldToTell holds that what a site cannot tell is named, and is no
// fault.
func TestASiteTooOldToTell(t *testing.T) {
	w := newWorld(t)
	e := giteaOf(forgeapi.ProductGitea, "1.27.3")(t)
	e.repo(1, "ann/app")
	e.pull(1, "ann/app", 1, "good", "success", true)
	e.run(1, "ann/app", 100, day, false)
	w.other = map[string]*elsewhere{"https://code.example": e}
	connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example", Key: "k"}))
	w.mustRead(t, 1)
	list := w.expect(t, "an old Gitea", "good: ready")
	if !slices.Equal(list.Missing, []string{"code.example/ann: runs"}) {
		t.Errorf("missing = %q", list.Missing)
	}
	if site := get[app.SiteList](t, w, "/api/sites").Items[0]; site.Runs.Code != "not_offered" || site.Product != "gitea" || !slices.Equal(site.Accounts, []string{"ann"}) {
		t.Errorf("the site = %+v", site)
	}
	if got := w.problems(t); len(got) != 0 {
		t.Errorf("the problems = %q", got)
	}
}

// TestTwoKeysForOneRepository holds that a repository two connections can see
// is read once, stays when it changes hands, and never vanishes in between.
func TestTwoKeysForOneRepository(t *testing.T) {
	w := newWorld(t)
	e := gitLab(t)
	e.repo(1, "tools/small/app")
	e.pull(1, "tools/small/app", 1, "good", "success", true)
	w.other = map[string]*elsewhere{"https://code.example": e}
	for _, group := range []string{"tools", "tools/small"} {
		connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example", Key: "k", Accounts: []string{group}}))
	}
	for range 2 {
		w.mustRead(t, 1)
		w.mustRead(t, 2)
		w.expect(t, "read by both", "good: ready")
		if got := w.waiting(t, "?site=1").lines(); len(got) != 1 {
			t.Errorf("it left the connection that had it first: %q", got)
		}
	}
	if a := w.call(t, "DELETE", "/api/sites/1", nil); a.status != http.StatusNoContent {
		t.Fatalf("remove = %d %s", a.status, a.body)
	}
	w.mustRead(t, 2)
	w.expect(t, "the other has it now", "good: ready")
}

// TestAnAccountThatIsGone holds that one account of a key that cannot be read
// is named, keeps what was read of it, and holds nobody else up.
func TestAnAccountThatIsGone(t *testing.T) {
	w := newWorld(t)
	e := giteaLike(forgeapi.ProductForgejo)(t)
	e.repo(1, "ann/app")
	e.repo(2, "tools/kit")
	e.pull(1, "ann/app", 1, "mine", "success", true)
	e.pull(2, "tools/kit", 2, "of the group", "success", true)
	w.other = map[string]*elsewhere{"https://code.example": e}
	connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example", Key: "k", Accounts: []string{"tools", "ann"}}))
	w.mustRead(t, 1)
	w.expect(t, "at first", "mine: ready", "of the group: ready")
	e.say("GET /orgs/tools", http.StatusNotFound)
	e.say("GET /users/tools", http.StatusNotFound)
	e.say("GET /users/tools/repos", http.StatusNotFound)
	e.pull(1, "ann/app", 3, "new", "success", true)
	if got := w.read(t, 1); !slices.Equal(got, []string{"failed unknown_account", "failed unknown_account", "failed unknown_account"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	list := w.expect(t, "one account is gone", "mine: ready", "new: ready", "of the group: ready")
	if !slices.Equal(list.Missing, []string{"code.example/tools: issues", "code.example/tools: pulls", "code.example/tools: runs"}) {
		t.Errorf("missing = %q", list.Missing)
	}
}

// TestAnAccountWhoseListIsRefused holds that the gap has the name of the
// account it is in, and that the other one is read.
func TestAnAccountWhoseListIsRefused(t *testing.T) {
	w := newWorld(t)
	e := gitLab(t)
	e.repo(1, "ann/app")
	e.repo(2, "tools/kit")
	e.pull(1, "ann/app", 1, "good", "success", true)
	e.issue(1, "ann/app", 2, "asked", "bob")
	e.say("GET /groups/70/issues", http.StatusForbidden)
	e.say("GET /groups/70/merge_requests", http.StatusForbidden)
	w.other = map[string]*elsewhere{"https://code.example": e}
	connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example", Key: "k", Accounts: []string{"ann", "tools"}}))
	if got := w.read(t, 1); !slices.Equal(got, []string{"failed not_allowed", "failed not_allowed", "done"}) {
		t.Fatalf("the readings = %q\n%s", got, w.log.text())
	}
	list := w.expect(t, "one group refuses", "asked: from_others", "good: ready")
	if !slices.Equal(list.Missing, []string{"code.example/tools: issues", "code.example/tools: pulls"}) {
		t.Errorf("missing = %q", list.Missing)
	}
}

// TestManyPullRequests holds that a site that is asked for the checks of each
// one is asked for all of them.
func TestManyPullRequests(t *testing.T) {
	w := newWorld(t)
	e := giteaLike(forgeapi.ProductForgejo)(t)
	e.repo(1, "ann/app")
	for n := range 45 {
		e.pull(1, "ann/app", n+1, "broken", "failure", false)
	}
	w.other = map[string]*elsewhere{"https://code.example": e}
	connected(t, w.call(t, "POST", "/api/sites", app.SiteConnect{Server: "https://code.example:443/", Key: "k"}))
	w.mustRead(t, 1)
	if list := w.waiting(t, "?reason=checks_fail&limit=1"); *list.Total != 45 || len(list.Missing) != 0 {
		t.Errorf("%d of 45 failed, missing %q", *list.Total, list.Missing)
	}
}
