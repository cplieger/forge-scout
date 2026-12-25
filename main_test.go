package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/forgeapi/connect"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/api"
	"github.com/cplieger/go/core/sealed"
)

const address = "https://scout.home.example"

var (
	ann  = forgeapi.Owner{Login: "ann", ForgeID: 5, Kind: forgeapi.OwnerUser}
	octo = forgeapi.Owner{Login: "octo-org", ForgeID: 7, Kind: forgeapi.OwnerOrg}

	appKey = sync.OnceValue(func() string {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
	})
	holds = map[string]string{"metadata": "read", "pull_requests": "read", "issues": "read", "checks": "read", "statuses": "read", "actions": "read"}
)

// world is forge-scout beside a GitHub made of software.
type world struct {
	hub   *githubtest.Fake
	other map[string]*elsewhere // by address
	scout *scout
	log   *safeLog
	set   *settings
	seal  *sealed.Sealer
	stop  func()
	url   string
}

type safeLog struct {
	b  strings.Builder
	mu sync.Mutex
}

func (l *safeLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *safeLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{hub: githubtest.NewTLS(t, forgeapi.ProductGitHubCom), log: &safeLog{}, set: testSettings(t), seal: sealed.NewEphemeral()}
	w.hub.Owners.Add(ann)
	w.hub.Owners.Add(octo)
	w.start(t)
	return w
}

func testSettings(t *testing.T) *settings {
	t.Helper()
	data := t.TempDir()
	return &settings{data: data, copies: filepath.Join(data, "copies"), url: address}
}

func (w *world) start(t *testing.T) {
	t.Helper()
	site, opts := w.hub.Connection()
	site.Credential, site.Anonymous = nil, false
	ctx, cancel := context.WithCancel(context.Background())
	s, err := openScout(ctx, w.set, w.seal, slog.New(slog.NewTextHandler(w.log, nil)), func(address string) (forgeapi.Connection, []forgeapi.Option) {
		if e := w.other[address]; e != nil {
			return e.conn, e.opts
		}
		return site, opts
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	w.scout = s
	var side sync.WaitGroup
	side.Go(func() { s.runner.Run(ctx) })
	srv := httptest.NewServer(s.api.For(s.door.ServerGuard))
	w.url = srv.URL
	w.stop = sync.OnceFunc(func() {
		cancel()
		side.Wait()
		s.api.Stop()
		srv.Close()
		if err := s.close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() { w.stop() })
}

type answer struct {
	header http.Header
	body   string
	status int
}

func (w *world) call(t *testing.T, method, path string, body any) answer {
	t.Helper()
	var in io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		in = strings.NewReader(string(text))
	}
	req, err := http.NewRequestWithContext(t.Context(), method, w.url+path, in)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{status: res.StatusCode, header: res.Header, body: string(text)}
}

func get[T any](t *testing.T, w *world, path string) T {
	t.Helper()
	var out T
	a := w.call(t, "GET", path, nil)
	if a.status != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, a.status, a.body)
	}
	if err := json.Unmarshal([]byte(a.body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// connect makes an App of owner in GitHub's form, accepts it and, if install,
// has it installed on the whole account.
func (w *world) connect(t *testing.T, owner forgeapi.Owner, number int64, install bool) {
	t.Helper()
	made := githubtest.App{ID: number, Slug: "forge-scout", Name: "forge-scout-" + owner.Login, ClientID: fmt.Sprintf("Iv23%d", number), Owner: owner, Permissions: holds}
	code := fmt.Sprintf("code-%d", number)
	w.hub.Apps.SetApp(&made)
	w.hub.Apps.AddManifest(code, &githubtest.Manifest{PEM: appKey(), ClientSecret: "client-secret", WebhookSecret: "hook-secret", App: made})
	if install {
		w.install(owner, number)
	}
	a := w.call(t, "POST", "/api/github-apps", map[string]any{"account": owner.Login, "organization": owner.Kind == forgeapi.OwnerOrg})
	var link struct {
		Link string `json:"link"`
	}
	if err := json.Unmarshal([]byte(a.body), &link); err != nil || a.status != http.StatusOK {
		t.Fatalf("start = %d %s", a.status, a.body)
	}
	page := w.call(t, "GET", strings.TrimPrefix(link.Link, address), nil)
	to, err := url.Parse(html.UnescapeString(regexp.MustCompile(`action="([^"]+)"`).FindStringSubmatch(page.body)[1]))
	if err != nil {
		t.Fatal(err)
	}
	if back := w.call(t, "GET", "/api/github-apps/return?code="+code+"&state="+to.Query().Get("state"), nil); back.status != http.StatusOK || !strings.Contains(back.body, "The App is made") {
		t.Fatalf("the way back = %d %s", back.status, back.body)
	}
	list := get[connect.GitHubAppList](t, w, "/api/github-apps/waiting")
	if len(list.Items) != 1 {
		t.Fatalf("what waits for a yes = %+v", list)
	}
	if a := w.call(t, "POST", "/api/github-apps/waiting/"+list.Items[0].ID+"/accept", nil); a.status != http.StatusOK {
		t.Fatalf("accept = %d %s", a.status, a.body)
	}
}

func (w *world) install(owner forgeapi.Owner, number int64) {
	w.hub.Apps.AddInstallation(&githubtest.Installation{ID: number * 100, Account: owner, Permissions: holds})
}

// read runs all readings of a site to their end and answers how they ended.
func (w *world) read(t *testing.T, site int) (states []string) {
	t.Helper()
	for _, path := range []string{"read-pulls", "read-issues", "read-runs"} {
		a := w.call(t, "POST", fmt.Sprintf("/api/sites/%d/%s", site, path), nil)
		id := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(a.body)
		if a.status/100 != 2 || id == nil {
			t.Fatalf("%s = %d %s", path, a.status, a.body)
		}
		j, err := w.scout.runner.Wait(t.Context(), id[1])
		if err != nil {
			t.Fatal(err)
		}
		states = append(states, strings.TrimSpace(string(j.State)+" "+j.Code))
	}
	return states
}

func (w *world) mustRead(t *testing.T, site int) {
	t.Helper()
	if got := w.read(t, site); !slices.Equal(got, []string{"done", "done", "done"}) {
		t.Fatalf("the readings of site %d = %q\n%s", site, got, w.log.text())
	}
}

type list struct {
	api.List[app.WaitingItem]
}

// lines is the list as short lines: title, then the reasons.
func (l *list) lines() []string {
	out := make([]string, len(l.Items))
	for i := range l.Items {
		out[i] = l.Items[i].Title + ":"
		for _, r := range l.Items[i].Reasons {
			out[i] += " " + string(r)
		}
	}
	return out
}

func (w *world) waiting(t *testing.T, query string) *list {
	t.Helper()
	return &list{get[api.List[app.WaitingItem]](t, w, "/api/waiting"+query)}
}

func (w *world) expect(t *testing.T, what string, want ...string) *list {
	t.Helper()
	l := w.waiting(t, "")
	if got := l.lines(); !slices.Equal(got, want) {
		t.Errorf("%s: what waits =\n\t%s\nwant\n\t%s", what, strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
	return l
}

const day = 24 * time.Hour

// begun is the one moment all dates of the tests count from, so that two of the
// same age are the same.
var begun = time.Now().UTC().Truncate(time.Second)

func ago(d time.Duration) time.Time { return begun.Add(-d) }

func (w *world) repo(owner forgeapi.Owner, id int64, name string, more ...func(*githubtest.Repo)) {
	r := &githubtest.Repo{ID: id, Name: name, Owner: owner, DefaultBranch: "main", UpdatedAt: ago(day)}
	for _, m := range more {
		m(r)
	}
	w.hub.AddRepo(r)
}

func (w *world) pull(repo string, number int, title string, more ...func(*githubtest.PullRequest)) {
	p := &githubtest.PullRequest{
		Number: number, Title: title, State: "OPEN", Author: "ann", AuthorType: "User", HeadRef: "topic", HeadRepo: repo, BaseRef: "main",
		HeadSHA: fmt.Sprintf("%040d", number), Mergeable: "MERGEABLE", MergeState: "CLEAN", CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day),
	}
	for _, m := range more {
		m(p)
	}
	w.hub.Commits.Add(repo, &githubtest.Commit{SHA: p.HeadSHA})
	w.hub.Pulls.Add(repo, p)
}

func (w *world) issue(repo string, number int, title, author string, more ...func(*githubtest.Issue)) {
	i := &githubtest.Issue{ID: int64(number), Number: number, Title: title, State: "open", Author: author, AuthorType: "User", CreatedAt: ago(3 * day), UpdatedAt: ago(2 * day)}
	for _, m := range more {
		m(i)
	}
	w.hub.Issues.Add(repo, i)
}

func (w *world) check(repo string, number int, conclusion string) {
	w.hub.Commits.AddCheckRun(repo, fmt.Sprintf("%040d", number), &githubtest.CheckRun{Name: "ci", Status: "completed", Conclusion: conclusion, StartedAt: ago(day), CompletedAt: ago(day)})
}

func (w *world) run(repo string, repoID, id int64, age time.Duration, conclusion string, more ...func(*githubtest.WorkflowRun)) {
	r := &githubtest.WorkflowRun{
		ID: id, RunNumber: id, Repo: repo, RepoID: repoID, WorkflowID: 1, Name: "run title", DisplayTitle: "run title", Path: ".github/workflows/ci.yaml",
		HeadBranch: "main", HeadSHA: fmt.Sprintf("%040d", id), Event: "push", Status: "completed", Conclusion: conclusion,
		CreatedAt: ago(age), StartedAt: ago(age), UpdatedAt: ago(age - time.Minute), WebURL: fmt.Sprintf("https://example.org/runs/%d", id),
	}
	for _, m := range more {
		m(r)
	}
	w.hub.Actions.AddRun(r)
}

func (w *world) workflow(repo, state string) {
	w.hub.Actions.AddWorkflow(repo, &githubtest.Workflow{ID: 1, Name: "CI", Path: ".github/workflows/ci.yaml", State: state, CreatedAt: ago(90 * day), UpdatedAt: ago(90 * day)})
}

func TestTheThinLine(t *testing.T) {
	w := newWorld(t)
	if l := w.expect(t, "nothing connected"); !slices.Equal(l.Missing, []string{"no account is connected"}) {
		t.Errorf("with no account the list does not say so: missing = %q", l.Missing)
	}
	if a := w.call(t, "GET", "/api/waiting?site=1", nil); a.status != http.StatusNotFound {
		t.Errorf("a site that is not there = %d %s", a.status, a.body)
	}
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "old", func(r *githubtest.Repo) { r.Archived = true })
	w.repo(octo, 3, "tool", func(r *githubtest.Repo) { r.Private = true })

	blocked := func(p *githubtest.PullRequest) { p.MergeState = "BLOCKED" }
	w.pull("ann/app", 1, "broken")
	w.check("ann/app", 1, "failure")
	w.pull("ann/app", 2, "good")
	w.check("ann/app", 2, "success")
	w.pull("ann/app", 3, "from bob", blocked, func(p *githubtest.PullRequest) { p.Author = "bob" })
	w.pull("ann/app", 4, "a draft of bob", func(p *githubtest.PullRequest) { p.Author, p.Draft, p.MergeState = "bob", true, "DRAFT" })
	w.pull("ann/app", 5, "from a robot", blocked, func(p *githubtest.PullRequest) { p.Author, p.AuthorType = "robot", "Bot" })
	w.pull("ann/app", 6, "forgotten", blocked, func(p *githubtest.PullRequest) { p.UpdatedAt = ago(40 * day) })
	w.pull("ann/app", 7, "merges by itself", func(p *githubtest.PullRequest) { p.AutoMerge = true })
	w.pull("ann/old", 8, "in the archive")
	w.pull("octo-org/tool", 9, "of the organisation", func(p *githubtest.PullRequest) { p.Author, p.UpdatedAt = "carl", ago(day) })

	w.workflow("octo-org/tool", "active")
	w.run("octo-org/tool", 3, 100, 5*day, "success")
	w.run("octo-org/tool", 3, 101, 4*day, "failure")
	w.run("octo-org/tool", 3, 102, 3*day, "failure")
	w.run("octo-org/tool", 3, 103, 2*day, "cancelled")
	w.run("octo-org/tool", 3, 104, day, "success", func(r *githubtest.WorkflowRun) { r.Event = "pull_request" })
	w.run("octo-org/tool", 3, 105, day, "success", func(r *githubtest.WorkflowRun) { r.HeadBranch = "topic" })
	w.workflow("ann/app", "disabled_inactivity")

	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	w.connect(t, octo, 12, true)
	w.mustRead(t, 2)

	want := []string{"CI: main_fails", "broken: checks_fail", "from bob: from_others", "good: ready", "of the organisation: ready", "CI: switched_off", "forgotten: idle"}
	l := w.expect(t, "at first", want...)
	if l.AsOf == nil || len(l.Missing) != 0 || *l.Total != len(want) || l.Counts["reason"]["ready"] != 2 {
		t.Errorf("as_of %v, missing %v, total %d, counts %v", l.AsOf, l.Missing, *l.Total, l.Counts)
	}
	if f := &l.Items[0]; f.Failures.Count != 2 || f.Failures.AtLeast || f.Since.Sub(ago(4*day)).Abs() > time.Minute || f.Link != "https://example.org/runs/102" {
		t.Errorf("the failing workflow = %+v", *f)
	}

	var paged []string
	next := ""
	for range want {
		p := w.waiting(t, "?limit=2"+next)
		paged = append(paged, p.lines()...)
		if p.Next == nil {
			break
		}
		next = "&next=" + url.QueryEscape(*p.Next)
	}
	if !slices.Equal(paged, want) {
		t.Errorf("page by page = %q", paged)
	}
	if got := w.waiting(t, "?reason=ready&site=2").lines(); !slices.Equal(got, []string{"of the organisation: ready"}) {
		t.Errorf("one reason of one site = %q", got)
	}
	if got := w.waiting(t, "?reason=idle&reason=main_fails").lines(); !slices.Equal(got, []string{"CI: main_fails", "forgotten: idle"}) {
		t.Errorf("two reasons = %q", got)
	}

	if a := w.call(t, "PUT", "/api/sites/2", app.SiteEdit{You: "dora"}); a.status != http.StatusNoContent {
		t.Fatalf("say who I am = %d %s", a.status, a.body)
	}
	if got := w.waiting(t, "?reason=from_others&site=2"); len(got.Items) != 1 {
		t.Errorf("from others in the organisation = %q", got.lines())
	}
	sites := get[app.SiteList](t, w, "/api/sites").Items
	if len(sites) != 2 || sites[0].Account != "ann" || sites[0].You != "ann" || sites[0].Repositories != 1 || sites[1].You != "dora" || !sites[1].Organization ||
		sites[1].Runs.Whole == nil || sites[1].Runs.Code != "" {
		t.Errorf("the sites = %+v", sites)
	}
	if text := w.log.text(); strings.Contains(text, "PRIVATE KEY") || strings.Contains(text, "level=ERROR") {
		t.Errorf("the log:\n%s", text)
	}
}
