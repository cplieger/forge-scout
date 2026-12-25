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
	run   func(id int64, path string, run int64, age time.Duration, passed bool)
	fail  func()
	group string
}

func sha(n int64) string { return fmt.Sprintf("%040x", n+1000) }

func gitLab(t *testing.T) *elsewhere {
	t.Helper()
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{ID: 5, NamespaceID: 50, Username: "ann", Name: "Ann", Scopes: []string{"read_api"}})
	f.Add(gitlabtest.Namespace{ID: 50, Path: "ann", Name: "Ann", UserID: 5, Kind: forgeapi.OwnerUser})
	f.Add(gitlabtest.Namespace{ID: 70, Path: "tools", Name: "Tools", Kind: forgeapi.OwnerOrg})
	merge := func(id int64, n int, title, state, checks string, mergeable bool) {
		status := map[bool]string{true: "MERGEABLE", false: "NOT_APPROVED"}[mergeable]
		f.MergeRequests.Add(id, &gitlabtest.MergeRequest{
			IID: n, Title: title, State: state, Author: "ann", SourceBranch: "topic", TargetBranch: "main", HeadSHA: sha(int64(n)),
			DetailedMergeStatus: status, Mergeable: mergeable, PipelineStatus: map[string]string{"failure": "FAILED", "success": "SUCCESS"}[checks], CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day),
		})
	}
	conn, opts := f.Connection()
	return &elsewhere{
		conn: conn, opts: opts, group: "tools",
		repo: func(id int64, path string) {
			f.AddProject(&gitlabtest.Project{ID: id, Path: path, Name: path[strings.Index(path, "/")+1:], DefaultBranch: "main", Visibility: "private", AccessLevel: 40, CreatedAt: ago(90 * day), LastActivityAt: ago(day)})
		},
		pull: func(id int64, _ string, n int, title, checks string, mergeable bool) {
			merge(id, n, title, "opened", checks, mergeable)
		},
		run: func(id int64, _ string, run int64, age time.Duration, passed bool) {
			f.Pipelines.Add(id, &gitlabtest.Pipeline{
				ID: run, IID: run, Ref: "main", SHA: sha(run), Source: "push", Status: map[bool]string{true: "success", false: "failed"}[passed], CreatedAt: ago(age), UpdatedAt: ago(age),
			})
		},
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
			conn: conn, opts: opts, group: "tools",
			repo: func(id int64, path string) {
				owner, name, _ := strings.Cut(path, "/")
				f.AddRepo(&giteatest.Repo{ID: id, Owner: owner, Name: name, DefaultBranch: "main", Private: true, Push: true, HasIssues: true, CreatedAt: ago(90 * day), UpdatedAt: ago(day)})
				f.Pulls.AddBranch(path, &giteatest.Branch{Name: "main"})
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
			e.pull(1, "ann/app", 1, "broken", "failure", false)
			e.pull(1, "ann/app", 2, "good", "success", true)
			e.pull(2, "tools/kit", 3, "in the group", "success", true)
			e.run(2, "tools/kit", 100, 3*day, true)
			e.run(2, "tools/kit", 101, 2*day, false)
			e.run(1, "ann/app", 102, day, true)

			ask := app.SiteConnect{Server: "https://code.example/", Key: "a-token", Accounts: []string{"ann", "tools"}, Try: true}
			got := connected(t, w.call(t, "POST", "/api/sites", ask))
			want := []app.SiteAccount{{Account: "ann", Repositories: 1}, {Account: "tools", Repositories: 2}}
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
			list := w.expect(t, "at first", failing(name)+": main_fails", "broken: checks_fail", "good: ready", "in the group: ready")
			if len(list.Missing) != 0 || list.AsOf == nil {
				t.Errorf("missing %q, as_of %v", list.Missing, list.AsOf)
			}
			if f := list.Items[0]; f.Repository != "tools/kit" || f.Failures == nil || f.Failures.Count != 1 || f.Failures.AtLeast {
				t.Errorf("the failing one = %+v", f)
			}

			e.run(2, "tools/kit", 103, day/2, true)
			w.mustRead(t, 1)
			w.expect(t, "it passes again", "broken: checks_fail", "good: ready", "in the group: ready")

			e.fail()
			if got := w.read(t, 1); got[0] != "failed unreachable" {
				t.Fatalf("a site that does not answer = %q\n%s", got, w.log.text())
			}
			list = w.expect(t, "stopped", "broken: checks_fail", "good: ready", "in the group: ready")
			if !slices.Contains(list.Missing, "code.example/ann: pulls") {
				t.Errorf("missing = %q", list.Missing)
			}
			if strings.Contains(w.log.text(), "a-token") {
				t.Error("the log holds the key")
			}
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
